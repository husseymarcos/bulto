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

	"app/models"
)

const (
	// DefaultCacheEntries caps how many unlocked catalog link payloads stay
	// resident in one process.
	DefaultCacheEntries = 256
	// DefaultCacheBytes caps the combined pre-encoded JSON size held in the
	// cache so large multi-thousand-product catalogs cannot exhaust memory.
	DefaultCacheBytes = 64 << 20
	// DefaultCacheTTL bounds how long an entry may be served even if an
	// out-of-band write bypassed workspace catalog_version bumps.
	DefaultCacheTTL = 5 * time.Minute

	// pageLoadTimeout bounds a shared load, which no visitor's request does.
	pageLoadTimeout = 30 * time.Second
)

// CachedPage is the pre-encoded catalog payload for one visit. When
// Locked is true, ProductsJSON, CategoriesJSON, and CoverImage are
// always empty.
type CachedPage struct {
	Locked         bool
	ProductsJSON   jsontext.Value
	CategoriesJSON jsontext.Value
	CoverImage     string
}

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
	productsJSON   jsontext.Value
	categoriesJSON jsontext.Value
	coverImage     string
}

func (p cachedPayload) sizeBytes() int {
	return len(p.productsJSON) + len(p.categoriesJSON) + len(p.coverImage)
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
	// Superseded versions of this link can never be served again (the
	// version only grows), so drop them instead of letting them occupy
	// the entry and byte budgets until LRU eviction reaches them.
	stale := make([]pageCacheKey, 0, 1)
	for existing := range c.items {
		if existing != key && existing.workspaceID == key.workspaceID && existing.linkID == key.linkID {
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
		ProductsJSON:   p.productsJSON,
		CategoriesJSON: p.categoriesJSON,
		CoverImage:     p.coverImage,
	}
}

func cacheKeyFor(v Visit) pageCacheKey {
	return pageCacheKey{
		workspaceID:    v.Workspace.ID,
		linkID:         v.Link.ID,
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
	productsJSON, err := json.Marshal(page.Products, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return cachedPayload{}, err
	}
	categoriesJSON, err := json.Marshal(page.Categories, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return cachedPayload{}, err
	}
	return cachedPayload{
		productsJSON:   jsontext.Value(productsJSON),
		categoriesJSON: jsontext.Value(categoriesJSON),
		coverImage:     page.CoverImage,
	}, nil
}
