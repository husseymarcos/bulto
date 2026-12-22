package feature_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/catalogimport"
	"app/catalogwrite"
	"app/database/factories"
	"app/models"
	"app/pricelists"
	"app/productimages"
	"app/services"
	"app/sharelinks"
	"app/tests"
)

func TestPublicCatalogCachedResponseIsByteIdentical(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()

	cat := s.client.Create(factories.Category.Recycle(s.workspace), func(c *models.Category) {
		c.Name = `Bazar & <Hogar>`
		c.Slug = "bazar-hogar"
	})
	desc := `Caja <script>alert("x")</script> & embalaje`
	if err := model.Update(ctx, &s.products[0], db.Values{
		"name":        `Lámpara <LED> "Pro" & Co`,
		"description": desc,
		"category_id": cat.ID,
	}); err != nil {
		t.Fatal(err)
	}
	tier := s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", s.products[0]), func(tier *models.PackagingTier) {
		tier.Label = "Caja x12"
		tier.UnitsPerPack = 12
	})
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: s.workspace.ID, PriceListID: s.list.ID,
		PackagingTierID: tier.ID, UnitPriceCents: 123456,
	}); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.products[0].ID,
		StoragePath: "products/p0/orig.jpg", ThumbPath: strPtr("products/p0/thumb.webp"),
	}); err != nil {
		t.Fatal(err)
	}
	link := s.createLink(t, nil)

	guest := s.client.NewBrowser()
	// First request warms session cookie and populates cache.
	first := guest.Get("/c/" + link.Token)
	first.AssertOK()

	cache := services.From(ctx).CatalogPages
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1", cache.Len())
	}

	// Second request (cache hit) vs third request after clearing cache (cold miss)
	// with the same buyer session must be 100% byte-identical.
	cachedBody := guest.Get("/c/" + link.Token).AssertOK().Body
	cache.Clear()
	uncachedBody := guest.Get("/c/" + link.Token).AssertOK().Body

	if cachedBody != uncachedBody {
		t.Fatalf("cached and uncached HTML responses differ (len %d vs %d)", len(cachedBody), len(uncachedBody))
	}
}

func TestPublicCatalogCacheInvalidatesOnMutations(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, nil)
	tier := s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", s.products[0]), func(tier *models.PackagingTier) {
		tier.Label = "Unidad"
		tier.UnitsPerPack = 1
		tier.MinPacks = 1
	})
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: s.workspace.ID, PriceListID: s.list.ID,
		PackagingTierID: tier.ID, UnitPriceCents: 1000,
	}); err != nil {
		t.Fatal(err)
	}

	guest := s.client.NewBrowser()

	// Warm cache.
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.name", "Producto 1").
		AssertProp("products.0.tiers.0.unit_price_cents", "1000")

	// 1. Product update invalidates cache.
	updated, err := catalogwrite.New(s.workspace.ID).SaveProduct(ctx, s.products[0], catalogwrite.ProductInput{
		SKU: s.products[0].SKU, Name: "Producto 1 Editado",
		StockStatus: models.InStock, Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.products[0] = updated
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.name", "Producto 1 Editado")

	// 2. Price update invalidates cache.
	newCents := int64(2500)
	if err := pricelists.New(s.workspace.ID).SetPrice(ctx, s.list.ID, tier.ID, &newCents); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.tiers.0.unit_price_cents", "2500")

	// 3. Packaging tier update invalidates cache.
	if _, err := catalogwrite.New(s.workspace.ID).SetTiers(ctx, s.products[0], []catalogwrite.TierInput{
		{ID: tier.ID, Label: "Pack x6", UnitsPerPack: 6, MinPacks: 2},
	}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.tiers.0.label", "Pack x6").
		AssertProp("products.0.tiers.0.units_per_pack", 6)

	// 4. Category create/assign/rename invalidates cache.
	cat, err := catalogwrite.New(s.workspace.ID).SaveCategory(ctx, models.Category{}, "Ferretería", "ferreteria")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogwrite.New(s.workspace.ID).SaveProduct(ctx, s.products[0], catalogwrite.ProductInput{
		CategoryID: &cat.ID, SKU: s.products[0].SKU, Name: "Producto 1 Editado",
		StockStatus: models.InStock, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("categories.0.name", "Ferretería")

	if _, err := catalogwrite.New(s.workspace.ID).SaveCategory(ctx, cat, "Ferretería Industrial", "ferreteria"); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("categories.0.name", "Ferretería Industrial")

	// 5. Price list ShowPrices toggle invalidates cache.
	hiddenList, err := pricelists.New(s.workspace.ID).Update(ctx, s.list, pricelists.Input{
		Name: s.list.Name, Currency: s.list.Currency, ShowPrices: false, IsDefault: s.list.IsDefault,
	})
	if err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("show_prices", false).
		AssertProp("products.0.tiers.0.hidden", true)

	// Restore ShowPrices=true for remaining checks. Update must receive
	// the returned list: model.Update skips values equal to the struct's
	// current fields, so passing the stale s.list would skip the change.
	if _, err := pricelists.New(s.workspace.ID).Update(ctx, hiddenList, pricelists.Input{
		Name: hiddenList.Name, Currency: hiddenList.Currency, ShowPrices: true, IsDefault: hiddenList.IsDefault,
	}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.tiers.0.unit_price_cents", "2500")

	// 6. Product image attach + OptimizeProductImage (worker) + remove invalidates cache.
	upload := writeTestPNGUpload(t)
	imgRow, err := productimages.New(s.workspace.ID).Attach(ctx, s.products[0], upload)
	if err != nil {
		t.Fatal(err)
	}
	// Attach dispatches OptimizeProductImage after commit; in this
	// harness the job may already have run inline and set thumb_path.
	// Reset the row to its pre-optimization state (original only, with
	// the version bump Attach performed) so the worker step below is
	// exercised deterministically.
	if _, err := db.Table("product_images").WhereEq("id", imgRow.ID).
		Update(ctx, db.Values{"thumb_path": nil}); err != nil {
		t.Fatal(err)
	}
	if err := models.BumpCatalogVersion(ctx, s.workspace.ID); err != nil {
		t.Fatal(err)
	}
	bodyAfterAttach := guest.Get("/c/" + link.Token).AssertOK().Body
	if !strings.Contains(bodyAfterAttach, imgRow.StoragePath) {
		t.Fatalf("expected attached image %q in catalog page", imgRow.StoragePath)
	}
	if strings.Contains(bodyAfterAttach, productimages.ThumbPath(imgRow)) {
		t.Fatalf("thumbnail %q shown before optimization ran", productimages.ThumbPath(imgRow))
	}

	// Simulate worker completing thumbnail optimization (updates thumb_path + bumps catalog_version).
	if err := (productimages.OptimizeProductImage{
		WorkspaceID: s.workspace.ID, ProductImageID: imgRow.ID,
	}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	thumbPath := productimages.ThumbPath(imgRow)
	bodyAfterOptimize := guest.Get("/c/" + link.Token).AssertOK().Body
	if !strings.Contains(bodyAfterOptimize, thumbPath) {
		t.Fatalf("expected optimized thumbnail %q in catalog page", thumbPath)
	}

	if err := productimages.New(s.workspace.ID).Remove(ctx, imgRow); err != nil {
		t.Fatal(err)
	}
	bodyAfterRemove := guest.Get("/c/" + link.Token).AssertOK().Body
	if strings.Contains(bodyAfterRemove, thumbPath) {
		t.Fatalf("removed image %q still present in catalog page", thumbPath)
	}

	// 7. Catalog import job (worker) invalidates cache.
	csvPath := fmt.Sprintf("imports/%d/cache-test.csv", s.workspace.ID)
	csvData := []byte("sku,name,tier_label,units_per_pack,min_packs,unit_price\nSKU-IMP-1,Importado Fresco,Unidad,1,1,4200\n")
	if err := storage.Put(ctx, csvPath, csvData); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: s.workspace.ID, ImportedByMemberID: s.admin.ID, PriceListID: s.list.ID,
		Filename: "cache-test.csv", StoragePath: csvPath, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	if err := (catalogimport.ImportCatalog{ImportID: imp.ID}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	bodyAfterImport := guest.Get("/c/" + link.Token).AssertOK().Body
	if !strings.Contains(bodyAfterImport, "Importado Fresco") {
		t.Fatalf("imported product not visible in catalog page after ImportCatalog job")
	}

	// 8. Share link update (curated picks) invalidates cache.
	picks := []int64{s.products[5].ID, s.products[4].ID, s.products[3].ID, s.products[2].ID, s.products[1].ID}
	if _, err := sharelinks.New(s.workspace.ID).Update(ctx, link, sharelinks.Input{
		Title: link.Title, PriceListID: s.list.ID, Scope: models.ScopeCurated,
		ProductIDs: picks, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.name", "Producto 6")

	// 9. Share link revoke immediately answers 404 despite warm cache.
	if err := sharelinks.New(s.workspace.ID).Revoke(ctx, link); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/" + link.Token).AssertNotFound()
}

func TestPublicCatalogCacheSafetyPINAndExpiry(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) { pl.ShowPrices = true })
	prod := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "PIN-SKU"
		p.Name = "Producto Confidencial"
	})
	tier := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", prod).State(factories.Units("Unidad", 1, 1)))
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 9999,
	}); err != nil {
		t.Fatal(err)
	}
	pinHash, err := hash.Make(ctx, "4321")
	if err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "pin-cache-safety-token", Title: "Catálogo Privado",
		Scope: models.ScopeFull, Active: true, PinHash: &pinHash,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	// Buyer 1 unlocks and warms the cache.
	buyer1 := client.NewBrowser()
	buyer1.PostJSON("/c/"+link.Token+"/unlock", map[string]any{"pin": "4321"}).
		AssertRedirect("/c/" + link.Token)
	buyer1.Get("/c/"+link.Token).AssertOK().
		AssertProp("locked", false).
		AssertProp("products.0.name", "Producto Confidencial")

	if services.From(ctx).CatalogPages.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1", services.From(ctx).CatalogPages.Len())
	}

	// Buyer 2 (locked) must NEVER see cached products or categories.
	buyer2 := client.NewBrowser()
	lockedResp := buyer2.Get("/c/"+link.Token).AssertOK().
		AssertProp("locked", true).
		AssertPropMissing("products").
		AssertPropMissing("categories")
	if strings.Contains(lockedResp.Body, "Producto Confidencial") {
		t.Fatal("locked buyer response leaked cached product name")
	}

	// Expiring the link immediately returns 404 even for the already-unlocked buyer.
	past := time.Now().Add(-time.Minute)
	if err := model.Update(ctx, &link, db.Values{"expires_at": &past}); err != nil {
		t.Fatal(err)
	}
	buyer1.Get("/c/" + link.Token).AssertNotFound()
}

type testFileUpload struct {
	path string
	ext  string
}

func (u testFileUpload) Open() (*os.File, error) { return os.Open(u.path) }
func (u testFileUpload) Extension() string       { return u.ext }

func writeTestPNGUpload(t *testing.T) testFileUpload {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return testFileUpload{path: p, ext: "png"}
}

func strPtr(s string) *string { return &s }
