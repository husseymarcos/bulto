package buyervisit

import (
	"container/list"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"go.laravel.com/db"

	"app/internal/compress"
	"app/models"
	"app/offers"
)

const (
	// DefaultCacheEntries caps how many unlocked catalog link payloads stay
	// resident in one process.
	DefaultCacheEntries = 256
	// DefaultCacheBytes caps the combined pre-encoded JSON size held in the
	// cache so large multi-thousand-product catalogs cannot exhaust memory.
	DefaultCacheBytes = 64 << 20
	// DefaultCacheTTL bounds how long an entry may be served even if
	// workspaces.catalog_version did not move.
	DefaultCacheTTL = 5 * time.Minute

	// pageLoadTimeout bounds a shared load, which no visitor's request does.
	pageLoadTimeout = 30 * time.Second
)

// CachedPage is the pre-encoded catalog payload for one visit. When
// Locked is true, ProductsJSON, CategoriesJSON, and CoverImage are
// always empty. ProductsJSON is the buyer page's payload: it leaves
// every product's description out, because buyers fetch descriptions on
// demand (a sheet open, the first search) instead of paying for all of
// them on the first load. [CachedPage.ProductsWithDescriptions] is the
// same payload with descriptions, for the member price book, whose
// search still reads them from the initial load.
type CachedPage struct {
	Locked       bool
	ProductsJSON jsontext.Value
	// ProductsDeflated is ProductsJSON compressed, see [CachedPage.Products].
	ProductsDeflated []byte
	products         compress.Chunk
	fullProducts     compress.Chunk
	CategoriesJSON   jsontext.Value
	CoverImage       string
}

// Products is the products prop for the buyer page, ready to go into a
// page: no descriptions.
func (p CachedPage) Products() compress.Chunk {
	if len(p.products.Deflated) > 0 {
		return p.products
	}
	return compress.Chunk{Raw: p.ProductsJSON, Deflated: p.ProductsDeflated}
}

// ProductsWithDescriptions is the products prop with descriptions,
// ready to go into a page.
func (p CachedPage) ProductsWithDescriptions() compress.Chunk {
	if len(p.fullProducts.Deflated) > 0 {
		return p.fullProducts
	}
	return p.Products()
}

// pageCacheKey has linkID 0 for full-catalog links and price book pages,
// whose payload depends only on the workspace, price list, and catalog version.
type pageCacheKey struct {
	workspaceID    int64
	linkID         int64
	catalogVersion int64
	priceListID    int64
	scope          models.LinkScope
	showPrices     bool
	currency       models.Currency
}

type cachedPayload struct {
	productsJSON     jsontext.Value
	productsDeflated []byte
	products         compress.Chunk
	fullProductsJSON jsontext.Value
	fullProducts     compress.Chunk
	categoriesJSON   jsontext.Value
	coverImage       string
}

func (p cachedPayload) sizeBytes() int {
	return len(p.productsJSON) + len(p.productsDeflated) + len(p.fullProductsJSON) +
		len(p.fullProducts.Deflated) + len(p.categoriesJSON) + len(p.coverImage)
}

type cacheEntry struct {
	key       pageCacheKey
	payload   cachedPayload
	size      int
	expiresAt time.Time
}

type pageFlight struct {
	done    chan struct{}
	payload cachedPayload
	err     error
}

// PageCache is a race-free, bounded LRU+TTL in-memory cache of unlocked
// buyer catalog page payloads (pre-encoded products and categories JSON
// plus cover image). Entries are keyed by workspace, link, and
// workspaces.catalog_version so mutations in any process sharing the
// database invalidate immediately on the next request.
type PageCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int
	ttl        time.Duration
	now        func() time.Time
	loadPage   func(context.Context, Visit) (cachedPayload, error)

	bytes    int
	lru      *list.List
	items    map[pageCacheKey]*list.Element
	inflight map[pageCacheKey]*pageFlight
}

// NewPageCache constructs a bounded cache. Non-positive limits fall back
// to DefaultCacheEntries, DefaultCacheBytes, and DefaultCacheTTL.
func NewPageCache(maxEntries, maxBytes int, ttl time.Duration) *PageCache {
	if maxEntries <= 0 {
		maxEntries = DefaultCacheEntries
	}
	if maxBytes <= 0 {
		maxBytes = DefaultCacheBytes
	}
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	return &PageCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ttl:        ttl,
		now:        time.Now,
		loadPage:   loadEncodedPage,
		lru:        list.New(),
		items:      make(map[pageCacheKey]*list.Element),
		inflight:   make(map[pageCacheKey]*pageFlight),
	}
}

// Page returns the cached catalog payload for v, loading and encoding it
// on a miss. Locked PIN-protected visits never read from or write to the
// cache and always return an empty locked page.
func (c *PageCache) Page(ctx context.Context, v Visit) (CachedPage, error) {
	if v.Locked() {
		return CachedPage{Locked: true}, nil
	}
	if c == nil {
		payload, err := loadEncodedPage(ctx, v)
		if err != nil {
			return CachedPage{}, err
		}
		return payload.toCachedPage(), nil
	}

	key := cacheKeyFor(v)
	now := c.now()

	c.mu.Lock()
	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*cacheEntry)
		if now.Before(entry.expiresAt) {
			c.lru.MoveToFront(elem)
			payload := entry.payload
			c.mu.Unlock()
			return payload.toCachedPage(), nil
		}
		c.removeElementLocked(elem)
	}
	if flight, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		return flight.wait(ctx)
	}
	flight := &pageFlight{done: make(chan struct{})}
	c.inflight[key] = flight
	c.mu.Unlock()

	// The load belongs to every visitor waiting on it, so it keeps running
	// when the one who started it leaves.
	go c.load(db.Concurrent(context.WithoutCancel(ctx)), key, v, flight)
	return flight.wait(ctx)
}

// PriceBook is the page a full-catalog link on list would show, for a
// member looking up prices without a link.
func (c *PageCache) PriceBook(ctx context.Context, workspace models.Workspace, list models.PriceList) (CachedPage, error) {
	return c.Page(ctx, Visit{
		Link:      models.CatalogLink{WorkspaceID: workspace.ID, PriceListID: list.ID, Scope: models.ScopeFull},
		Workspace: workspace, PriceList: list, Offer: offers.ForPriceList(list),
	})
}

func (f *pageFlight) wait(ctx context.Context) (CachedPage, error) {
	select {
	case <-f.done:
		if f.err != nil {
			return CachedPage{}, f.err
		}
		return f.payload.toCachedPage(), nil
	case <-ctx.Done():
		return CachedPage{}, context.Cause(ctx)
	}
}

func (c *PageCache) load(ctx context.Context, key pageCacheKey, v Visit, flight *pageFlight) {
	ctx, cancel := context.WithTimeout(ctx, pageLoadTimeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			flight.err = fmt.Errorf("buyervisit: loading catalog page panicked: %v\n%s", p, debug.Stack())
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.inflight, key)
		if flight.err == nil {
			c.putLocked(key, flight.payload, c.now())
		}
		close(flight.done)
	}()
	flight.payload, flight.err = c.loadPage(ctx, v)
}

// Len returns the number of entries currently stored in the cache.
func (c *PageCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}

// Clear drops all cached entries.
func (c *PageCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lru.Init()
	clear(c.items)
	c.bytes = 0
}

func (c *PageCache) putLocked(key pageCacheKey, payload cachedPayload, now time.Time) {
	size := payload.sizeBytes()
	if size > c.maxBytes {
		return
	}
	// Superseded versions of this link or price book can never be served
	// again (the version only grows), so drop them instead of letting them
	// occupy the entry and byte budgets until LRU eviction reaches them.
	stale := make([]pageCacheKey, 0, 1)
	for existing := range c.items {
		if existing.workspaceID == key.workspaceID && existing.linkID == key.linkID &&
			existing.catalogVersion < key.catalogVersion {
			stale = append(stale, existing)
		}
	}
	for _, existing := range stale {
		c.removeElementLocked(c.items[existing])
	}
	expiresAt := now.Add(c.ttl)
	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*cacheEntry)
		c.bytes -= entry.size
		entry.payload = payload
		entry.size = size
		entry.expiresAt = expiresAt
		c.bytes += size
		c.lru.MoveToFront(elem)
	} else {
		entry := &cacheEntry{
			key:       key,
			payload:   payload,
			size:      size,
			expiresAt: expiresAt,
		}
		c.items[key] = c.lru.PushFront(entry)
		c.bytes += size
	}
	for c.lru.Len() > c.maxEntries || c.bytes > c.maxBytes {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		c.removeElementLocked(oldest)
	}
}

func (c *PageCache) removeElementLocked(elem *list.Element) {
	entry := c.lru.Remove(elem).(*cacheEntry)
	delete(c.items, entry.key)
	c.bytes -= entry.size
}

func (p cachedPayload) toCachedPage() CachedPage {
	return CachedPage{
		ProductsJSON:     p.productsJSON,
		ProductsDeflated: p.productsDeflated,
		products:         p.products,
		fullProducts:     p.fullProducts,
		CategoriesJSON:   p.categoriesJSON,
		CoverImage:       p.coverImage,
	}
}

func cacheKeyFor(v Visit) pageCacheKey {
	linkID := v.Link.ID
	if v.Link.Scope == models.ScopeFull {
		linkID = 0
	}
	return pageCacheKey{
		workspaceID:    v.Workspace.ID,
		linkID:         linkID,
		catalogVersion: v.Workspace.CatalogVersion,
		priceListID:    v.Link.PriceListID,
		scope:          v.Link.Scope,
		showPrices:     v.PriceList.ShowPrices,
		currency:       v.PriceList.Currency,
	}
}

func loadEncodedPage(ctx context.Context, v Visit) (cachedPayload, error) {
	page, err := v.Page(ctx)
	if err != nil {
		return cachedPayload{}, err
	}
	fullJSON, err := json.Marshal(page.Products, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return cachedPayload{}, err
	}
	// The buyer payload drops descriptions entirely; the full payload
	// keeps them for the member price book. Both come from the one load.
	stripped := make([]offers.Product, len(page.Products))
	copy(stripped, page.Products)
	for i := range stripped {
		stripped[i].Description = nil
	}
	productsJSON, err := json.Marshal(stripped, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return cachedPayload{}, err
	}
	categoriesJSON, err := json.Marshal(page.Categories, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return cachedPayload{}, err
	}
	products, err := compress.NewChunk(productsJSON)
	if err != nil {
		return cachedPayload{}, err
	}
	fullProducts, err := compress.NewChunk(fullJSON)
	if err != nil {
		return cachedPayload{}, err
	}
	return cachedPayload{
		productsJSON:     jsontext.Value(productsJSON),
		productsDeflated: products.Deflated,
		products:         products,
		fullProductsJSON: jsontext.Value(fullJSON),
		fullProducts:     fullProducts,
		categoriesJSON:   jsontext.Value(categoriesJSON),
		coverImage:       page.CoverImage,
	}, nil
}
