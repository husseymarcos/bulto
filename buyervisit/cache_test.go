package buyervisit_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/buyervisit"
	"app/database/factories"
	"app/intent"
	"app/models"
	"app/offers"
	"app/tests"
)

func TestPageCacheHitsAndVersionInvalidation(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	cat := client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
		c.Name = "Iluminación & <LED>"
		c.Slug = "iluminacion-led"
	})
	prod := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-HTML"
		p.Name = `Lámpara <script>&"100W"</script>`
		p.CategoryID = &cat.ID
		desc := "Descripción que no viaja en la primera carga"
		p.Description = &desc
	})
	tier := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", prod).State(factories.Units("Caja x12", 12, 1)))
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 2500,
	}); err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "cache-hit-token", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	cache := buyervisit.NewPageCache(16, 1<<20, time.Minute)
	visit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "b1", Unlocked: true})

	// Compare cached output against direct uncached Visit.Page encoding.
	rawPage, err := visit.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantProducts, err := json.Marshal(rawPage.Products, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		t.Fatal(err)
	}
	wantCategories, err := json.Marshal(rawPage.Categories, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		t.Fatal(err)
	}

	got1, err := cache.Page(ctx, visit)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1", cache.Len())
	}
	// The buyer payload leaves descriptions out; the full payload (price
	// book) keeps them and matches the direct encoding.
	if bytes.Contains(got1.ProductsJSON, []byte("Descripción que no viaja")) {
		t.Fatalf("buyer products JSON carries a description: %s", got1.ProductsJSON)
	}
	stripped := make([]offers.Product, len(rawPage.Products))
	copy(stripped, rawPage.Products)
	for i := range stripped {
		stripped[i].Description = nil
	}
	wantStripped, err := json.Marshal(stripped, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got1.ProductsJSON, wantStripped) {
		t.Fatalf("buyer products JSON mismatch:\ngot:  %s\nwant: %s", got1.ProductsJSON, wantStripped)
	}
	if full := got1.ProductsWithDescriptions(); !bytes.Equal(full.Raw, wantProducts) {
		t.Fatalf("full products JSON mismatch:\ngot:  %s\nwant: %s", full.Raw, wantProducts)
	}
	if !bytes.Equal(got1.CategoriesJSON, wantCategories) {
		t.Fatalf("categories JSON mismatch:\ngot:  %s\nwant: %s", got1.CategoriesJSON, wantCategories)
	}

	// A visit that resolved its workspace before a write still holds the old
	// version, so it gets the cached bytes (proving a real cache hit).
	if err := model.Update(ctx, &prod, db.Values{"name": "Producto Modificado"}); err != nil {
		t.Fatal(err)
	}
	got2, err := cache.Page(ctx, visit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got2.ProductsJSON, wantStripped) {
		t.Fatalf("expected cache hit with original bytes, got %s", got2.ProductsJSON)
	}

	// The write moved the version, so the next visit misses and sees the new name.
	wsUpdated, err := model.Find[models.Workspace](ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if wsUpdated.CatalogVersion <= ws.CatalogVersion {
		t.Fatalf("CatalogVersion = %d, want it past %d", wsUpdated.CatalogVersion, ws.CatalogVersion)
	}
	visitUpdated := buyervisit.New(link, wsUpdated, list, intent.Buyer{SessionHash: "b1", Unlocked: true})
	got3, err := cache.Page(ctx, visitUpdated)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got3.ProductsJSON, []byte("Producto Modificado")) {
		t.Fatalf("expected updated product name after version bump, got %s", got3.ProductsJSON)
	}
}

func TestPageCacheLockedVisitNeverLeaksCachedData(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	prod := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SECRET-1"
		p.Name = "Producto Secreto"
	})
	if err := model.Create(ctx, &models.ProductImage{
		WorkspaceID: ws.ID, ProductID: prod.ID, StoragePath: "products/secret.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "cache-pin-token", Title: "Privado", Scope: models.ScopeFull, Active: true, PinHash: &pinHash,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	cache := buyervisit.NewPageCache(16, 1<<20, time.Minute)

	// Warm the cache with an unlocked buyer.
	unlockedVisit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "unlocked", Unlocked: true})
	unlockedPage, err := cache.Page(ctx, unlockedVisit)
	if err != nil {
		t.Fatal(err)
	}
	if unlockedPage.Locked || !bytes.Contains(unlockedPage.ProductsJSON, []byte("Producto Secreto")) {
		t.Fatalf("unlocked page missing expected product: %+v", unlockedPage)
	}

	// A locked buyer for the exact same link must receive nothing.
	lockedVisit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "locked", Unlocked: false})
	lockedPage, err := cache.Page(ctx, lockedVisit)
	if err != nil {
		t.Fatal(err)
	}
	if !lockedPage.Locked || len(lockedPage.ProductsJSON) != 0 || len(lockedPage.CategoriesJSON) != 0 || lockedPage.CoverImage != "" {
		t.Fatalf("locked page leaked cached data: %+v", lockedPage)
	}
}

func TestPageCacheTTLExpiration(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) { pl.ShowPrices = true })
	prod := client.Create(factories.Product.Recycle(ws), func(p *models.Product) { p.Name = "Antes" })
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "ttl-token", Title: "TTL", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	cache := buyervisit.NewPageCache(16, 1<<20, 15*time.Millisecond)
	visit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "ttl", Unlocked: true})

	p1, err := cache.Page(ctx, visit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(p1.ProductsJSON, []byte("Antes")) {
		t.Fatalf("expected Antes, got %s", p1.ProductsJSON)
	}

	if err := model.Update(ctx, &prod, db.Values{"name": "Después"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)

	p2, err := cache.Page(ctx, visit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(p2.ProductsJSON, []byte("Después")) {
		t.Fatalf("expected Después after TTL expiry, got %s", p2.ProductsJSON)
	}
}

func TestPageCacheConcurrentAccessRaceFree(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) { pl.ShowPrices = true })
	for i := range 10 {
		p := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
			p.SKU = fmt.Sprintf("CONC-%d", i)
			p.Name = fmt.Sprintf("Producto %d", i)
		})
		tier := client.Create(factories.PackagingTier.Recycle(ws).
			For("product", p).State(factories.Units("Unidad", 1, 1)))
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 1000,
		}); err != nil {
			t.Fatal(err)
		}
	}
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "conc-token", Title: "Concurrente", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	cache := buyervisit.NewPageCache(16, 1<<20, time.Minute)
	visit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "conc", Unlocked: true})

	const workers = 16
	results := make([][]byte, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			page, err := cache.Page(db.Concurrent(ctx), visit)
			errs[idx] = err
			results[idx] = page.ProductsJSON
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d err = %v", i, err)
		}
		if !bytes.Equal(results[i], results[0]) {
			t.Fatalf("worker %d returned different JSON than worker 0", i)
		}
	}
}

func TestPageCacheScopeFullDeduplicatesAcrossLinks(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	cat := client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
		c.Name = "Bebidas"
		c.Slug = "bebidas"
	})
	createPricedProduct := func(sku, name string) models.Product {
		p := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
			p.SKU = sku
			p.Name = name
			p.CategoryID = &cat.ID
		})
		tier := client.Create(factories.PackagingTier.Recycle(ws).
			For("product", p).State(factories.Units("Caja x6", 6, 1)))
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 1500,
		}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	prod1 := createPricedProduct("SKU-1", "Agua Mineral")
	prod2 := createPricedProduct("SKU-2", "Jugo Natural")

	createLink := func(token, title string, scope models.LinkScope, pinHash *string) models.CatalogLink {
		link := models.CatalogLink{
			WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
			Token: token, Title: title, Scope: scope, Active: true, PinHash: pinHash,
		}
		if err := model.Create(ctx, &link); err != nil {
			t.Fatal(err)
		}
		return link
	}
	fullLink1 := createLink("full-link-1", "Vendedor A", models.ScopeFull, nil)
	fullLink2 := createLink("full-link-2", "Vendedor B", models.ScopeFull, nil)
	pinHash, err := hash.Make(ctx, "1234")
	if err != nil {
		t.Fatal(err)
	}
	pinFullLink := createLink("full-link-pin", "Privado", models.ScopeFull, &pinHash)

	curatedLink1 := createLink("curated-1", "Selección 1", models.ScopeCurated, nil)
	curatedLink2 := createLink("curated-2", "Selección 2", models.ScopeCurated, nil)
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: ws.ID, CatalogLinkID: curatedLink1.ID, ProductID: prod1.ID, SortOrder: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: ws.ID, CatalogLinkID: curatedLink2.ID, ProductID: prod2.ID, SortOrder: 0,
	}); err != nil {
		t.Fatal(err)
	}

	cache := buyervisit.NewPageCache(16, 1<<20, time.Minute)
	noDB := db.Unavailable(errors.New("expected cache hit with 0 DB queries")).Context(ctx)

	// First ScopeFull link populates the shared cache entry.
	visitFull1 := buyervisit.New(fullLink1, ws, list, intent.Buyer{SessionHash: "b1", Unlocked: true})
	gotFull1, err := cache.Page(ctx, visitFull1)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1", cache.Len())
	}

	// Second ScopeFull link on the same (workspace, price list, catalog_version)
	// hits the shared entry with 0 DB queries.
	visitFull2 := buyervisit.New(fullLink2, ws, list, intent.Buyer{SessionHash: "b2", Unlocked: true})
	gotFull2, err := cache.Page(noDB, visitFull2)
	if err != nil {
		t.Fatalf("second ScopeFull link missed cache: %v", err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d after second ScopeFull link, want 1", cache.Len())
	}
	if !bytes.Equal(gotFull2.ProductsJSON, gotFull1.ProductsJSON) || !bytes.Equal(gotFull2.CategoriesJSON, gotFull1.CategoriesJSON) {
		t.Fatalf("second ScopeFull link returned different payload")
	}

	// PriceBook on the same price list also shares the ScopeFull entry.
	gotPriceBook, err := cache.PriceBook(noDB, ws, list)
	if err != nil {
		t.Fatalf("PriceBook missed shared ScopeFull cache: %v", err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d after PriceBook, want 1", cache.Len())
	}
	if !bytes.Equal(gotPriceBook.ProductsJSON, gotFull1.ProductsJSON) {
		t.Fatalf("PriceBook returned different payload")
	}

	// A locked PIN-protected ScopeFull link must still return an empty locked page
	// even though the shared ScopeFull entry is warm.
	lockedVisit := buyervisit.New(pinFullLink, ws, list, intent.Buyer{SessionHash: "locked", Unlocked: false})
	lockedPage, err := cache.Page(noDB, lockedVisit)
	if err != nil {
		t.Fatal(err)
	}
	if !lockedPage.Locked || len(lockedPage.ProductsJSON) != 0 || len(lockedPage.CategoriesJSON) != 0 || lockedPage.CoverImage != "" {
		t.Fatalf("locked ScopeFull visit leaked shared cache: %+v", lockedPage)
	}

	// ScopeCurated links still keep distinct entries per linkID.
	visitCurated1 := buyervisit.New(curatedLink1, ws, list, intent.Buyer{SessionHash: "c1", Unlocked: true})
	gotCurated1, err := cache.Page(ctx, visitCurated1)
	if err != nil {
		t.Fatal(err)
	}
	visitCurated2 := buyervisit.New(curatedLink2, ws, list, intent.Buyer{SessionHash: "c2", Unlocked: true})
	gotCurated2, err := cache.Page(ctx, visitCurated2)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 3 {
		t.Fatalf("cache.Len() = %d, want 3 (1 shared ScopeFull + 2 ScopeCurated)", cache.Len())
	}
	if !bytes.Contains(gotCurated1.ProductsJSON, []byte("Agua Mineral")) || bytes.Contains(gotCurated1.ProductsJSON, []byte("Jugo Natural")) {
		t.Fatalf("curatedLink1 unexpected products: %s", gotCurated1.ProductsJSON)
	}
	if !bytes.Contains(gotCurated2.ProductsJSON, []byte("Jugo Natural")) || bytes.Contains(gotCurated2.ProductsJSON, []byte("Agua Mineral")) {
		t.Fatalf("curatedLink2 unexpected products: %s", gotCurated2.ProductsJSON)
	}

	// Bumping catalog_version invalidates and sweeps the shared ScopeFull entry.
	if err := model.Update(ctx, &prod1, db.Values{"name": "Agua Mineral Gasificada"}); err != nil {
		t.Fatal(err)
	}
	wsUpdated, err := model.Find[models.Workspace](ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if wsUpdated.CatalogVersion <= ws.CatalogVersion {
		t.Fatalf("CatalogVersion = %d, want > %d", wsUpdated.CatalogVersion, ws.CatalogVersion)
	}
	gotUpdated2, err := cache.Page(ctx, buyervisit.New(fullLink2, wsUpdated, list, intent.Buyer{SessionHash: "b2", Unlocked: true}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(gotUpdated2.ProductsJSON, []byte("Agua Mineral Gasificada")) {
		t.Fatalf("expected updated product after catalog_version bump, got %s", gotUpdated2.ProductsJSON)
	}
	// Stale ScopeFull entry was swept; curated entries remain untouched.
	if cache.Len() != 3 {
		t.Fatalf("cache.Len() = %d after version bump, want 3 (stale ScopeFull swept)", cache.Len())
	}
	// fullLink1 on the new catalog_version hits the refreshed shared entry with 0 DB queries.
	gotUpdated1, err := cache.Page(noDB, buyervisit.New(fullLink1, wsUpdated, list, intent.Buyer{SessionHash: "b1", Unlocked: true}))
	if err != nil {
		t.Fatalf("fullLink1 missed refreshed shared entry: %v", err)
	}
	if !bytes.Equal(gotUpdated1.ProductsJSON, gotUpdated2.ProductsJSON) {
		t.Fatalf("fullLink1 and fullLink2 payloads diverged after refresh")
	}
}

func BenchmarkPageCacheScopeFullMultipleLinks(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	cat := client.Create(factories.Category.Recycle(ws))
	for i := range 50 {
		p := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
			p.SKU = fmt.Sprintf("BENCH-%03d", i)
			p.Name = fmt.Sprintf("Producto Benchmark %03d", i)
			p.CategoryID = &cat.ID
		})
		tier := client.Create(factories.PackagingTier.Recycle(ws).
			For("product", p).State(factories.Units("Caja x12", 12, 1)))
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: int64(1000 + i*100),
		}); err != nil {
			b.Fatal(err)
		}
	}

	const numLinks = 20
	visits := make([]buyervisit.Visit, numLinks)
	for i := range numLinks {
		link := models.CatalogLink{
			WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
			Token: fmt.Sprintf("bench-full-%02d", i), Title: fmt.Sprintf("Rep %02d", i),
			Scope: models.ScopeFull, Active: true,
		}
		if err := model.Create(ctx, &link); err != nil {
			b.Fatal(err)
		}
		visits[i] = buyervisit.New(link, ws, list, intent.Buyer{SessionHash: fmt.Sprintf("s-%02d", i), Unlocked: true})
	}

	var entries int
	b.ResetTimer()
	for b.Loop() {
		cache := buyervisit.NewPageCache(64, 64<<20, time.Minute)
		for _, visit := range visits {
			if _, err := cache.Page(ctx, visit); err != nil {
				b.Fatal(err)
			}
		}
		entries = cache.Len()
	}
	b.ReportMetric(float64(entries), "entries/op")
}
