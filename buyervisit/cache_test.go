package buyervisit_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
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
	if !bytes.Equal(got1.ProductsJSON, wantProducts) {
		t.Fatalf("products JSON mismatch:\ngot:  %s\nwant: %s", got1.ProductsJSON, wantProducts)
	}
	if !bytes.Equal(got1.CategoriesJSON, wantCategories) {
		t.Fatalf("categories JSON mismatch:\ngot:  %s\nwant: %s", got1.CategoriesJSON, wantCategories)
	}

	// Mutate DB row directly WITHOUT bumping catalog_version: cache must still
	// return the cached bytes (proving a real cache hit).
	if err := model.Update(ctx, &prod, db.Values{"name": "Producto Modificado"}); err != nil {
		t.Fatal(err)
	}
	got2, err := cache.Page(ctx, visit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got2.ProductsJSON, wantProducts) {
		t.Fatalf("expected cache hit with original bytes, got %s", got2.ProductsJSON)
	}

	// Bump catalog_version and reload workspace: cache must miss and serve the new name.
	if err := models.BumpCatalogVersion(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	wsUpdated, err := model.Find[models.Workspace](ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if wsUpdated.CatalogVersion != ws.CatalogVersion+1 {
		t.Fatalf("CatalogVersion = %d, want %d", wsUpdated.CatalogVersion, ws.CatalogVersion+1)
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
