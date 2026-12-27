package feature_test

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/productimages"
	"app/tests"
)

func TestAdminManagesCategoriesAndProductPackaging(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	categories, products := base+"/categories", base+"/products"

	client.PostJSON(categories, map[string]any{"name": "  Bazar  ", "slug": "BAZAR"}).AssertRedirect(categories)
	category, err := model.Query[models.Category]().WhereEq("workspace_id", workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	categoryURL := fmt.Sprintf("%s/%d", categories, category.ID)
	client.Get(categories).AssertInertia("Admin/Categories").AssertProp("categories.0.name", "Bazar")
	client.Get(categoryURL+"/edit").AssertInertia("Admin/Categories").AssertProp("category.slug", "bazar")
	client.PutJSON(categoryURL, map[string]any{"name": "Cocina", "slug": "cocina"}).AssertRedirect(categories)
	client.PostJSON(categories, map[string]any{"name": "Otra categoría", "slug": "cocina"}).AssertUnprocessable().AssertInvalid("slug")
	client.PostJSON(categories, map[string]any{"name": "Ñandú y más"}).AssertRedirect(categories)
	client.Get(categories).AssertProp("categories.1.slug", "nandu-y-mas")
	client.PostJSON(categories, map[string]any{"name": "Cocina"}).AssertUnprocessable().AssertInvalid("slug")
	client.PostJSON(categories, map[string]any{"name": "!!!"}).AssertUnprocessable().AssertInvalid("slug")

	form := map[string]any{
		"category_id": strconv.FormatInt(category.ID, 10), "sku": "TAZA-12", "name": "Taza",
		"description": "Cerámica", "stock_status": "low_stock", "active": false,
		"tiers": []map[string]any{
			{"id": 0, "label": "Unidad", "units_per_pack": "1", "min_packs": "1"},
			{"id": 0, "label": "Caja x12", "units_per_pack": "12", "min_packs": "2"},
			{"id": 0, "label": "Bulto x48", "units_per_pack": "48", "min_packs": "1"},
		},
	}
	client.Get(products + "/create").AssertInertia("Admin/ProductEditor")
	client.PostJSON(products, form).AssertRedirect(products)
	product, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).
		WhereEq("sku", "TAZA-12").With("packaging_tiers").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(product.PackagingTiers) != 3 {
		t.Fatalf("packaging tiers = %d, want 3", len(product.PackagingTiers))
	}
	productURL := fmt.Sprintf("%s/%d", products, product.ID)
	client.Get(products).AssertInertia("Admin/Products").AssertProp("products.data.0.active", false)
	client.Get(productURL+"/edit").AssertInertia("Admin/ProductEditor").
		AssertProp("product.packaging_tiers.1.min_packs", 2).AssertProp("product.category_id", category.ID)
	client.PostJSON(products, form).AssertUnprocessable().AssertInvalid("sku")
	client.DeleteJSON(categoryURL).AssertUnprocessable().AssertInvalid("delete")

	box, err := model.Query[models.PackagingTier]().WhereEq("product_id", product.ID).WhereEq("label", "Caja x12").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace))
	item := models.PriceListItem{WorkspaceID: workspace.ID, PriceListID: list.ID, PackagingTierID: box.ID, UnitPriceCents: 345}
	if err := model.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}

	form["name"], form["active"], form["category_id"] = "Taza blanca", true, nil
	form["tiers"] = []map[string]any{{"id": box.ID, "label": "Caja", "units_per_pack": 12, "min_packs": 1}}
	client.PutJSON(productURL, form).AssertRedirect(products)
	client.Get(productURL+"/edit").AssertInertia("Admin/ProductEditor").
		AssertProp("product.name", "Taza blanca").AssertProp("product.active", true).
		AssertProp("product.packaging_tiers.0.id", box.ID).AssertPropMissing("product.packaging_tiers.1")
	if _, err := model.Find[models.PriceListItem](ctx, item.ID); err != nil {
		t.Fatalf("price on the retained tier: %v", err)
	}

	form["name"] = "No se debe guardar"
	form["tiers"] = []map[string]any{{"id": box.ID, "label": "Caja", "units_per_pack": 0, "min_packs": 1}}
	client.PutJSON(productURL, form).AssertUnprocessable().AssertInvalid("tiers.0.units_per_pack")
	form["tiers"] = []map[string]any{{"id": product.PackagingTiers[0].ID + 100000, "label": "Caja", "units_per_pack": 12, "min_packs": 1}}
	client.PutJSON(productURL, form).AssertUnprocessable().AssertInvalid("tiers.0.id")
	client.Get(productURL+"/edit").AssertInertia("Admin/ProductEditor").AssertProp("product.name", "Taza blanca")
	client.DeleteJSON(categoryURL).AssertRedirect(categories)
	client.DeleteJSON(productURL).AssertRedirect(products)
	client.Get(productURL + "/edit").AssertNotFound()
}

func TestAdminCategoryIndexShowsCountsAndCovers(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	makeCategory := func(name, slug string) models.Category {
		t.Helper()
		category := models.Category{WorkspaceID: workspace.ID, Name: name, Slug: slug}
		if err := model.Create(ctx, &category); err != nil {
			t.Fatal(err)
		}
		return category
	}
	makeProduct := func(sku string, categoryID *int64) models.Product {
		t.Helper()
		product := models.Product{
			WorkspaceID: workspace.ID, CategoryID: categoryID, SKU: sku, Name: sku,
			StockStatus: models.InStock, Active: true,
		}
		if err := model.Create(ctx, &product); err != nil {
			t.Fatal(err)
		}
		return product
	}
	addPhoto := func(product models.Product, path string) {
		t.Helper()
		image := models.ProductImage{WorkspaceID: product.WorkspaceID, ProductID: product.ID, StoragePath: path}
		if err := model.Create(ctx, &image); err != nil {
			t.Fatal(err)
		}
	}

	almacen := makeCategory("Almacén", "almacen")
	bebidas := makeCategory("Bebidas", "bebidas")
	makeCategory("Vacía", "vacia")
	makeProduct("ALM-1", &almacen.ID)
	addPhoto(makeProduct("ALM-2", &almacen.ID), "products/alm-2.jpg")
	addPhoto(makeProduct("ALM-3", &almacen.ID), "products/alm-3.jpg")
	makeProduct("BEB-1", &bebidas.ID)
	makeProduct("SIN-CAT", nil)

	otherWorkspace := client.Create(factories.Workspace)
	otherCategory := models.Category{WorkspaceID: otherWorkspace.ID, Name: "Ajena", Slug: "ajena"}
	if err := model.Create(ctx, &otherCategory); err != nil {
		t.Fatal(err)
	}
	otherProduct := models.Product{
		WorkspaceID: otherWorkspace.ID, CategoryID: &otherCategory.ID, SKU: "AJE-1", Name: "Ajena",
		StockStatus: models.InStock, Active: true,
	}
	if err := model.Create(ctx, &otherProduct); err != nil {
		t.Fatal(err)
	}

	client.Get(base+"/categories").AssertInertia("Admin/Categories").
		AssertProp("categories.0.name", "Almacén").AssertProp("categories.0.products_count", 3).
		AssertProp("categories.1.name", "Bebidas").AssertProp("categories.1.products_count", 1).
		AssertProp("categories.2.name", "Vacía").AssertProp("categories.2.products_count", 0).
		AssertProp("categories.0.cover_url", "http://example.com/storage/products/alm-2.jpg").
		AssertProp("categories.1.cover_url", nil).AssertProp("categories.2.cover_url", nil).
		AssertPropMissing("categories.3")
}

func TestAdminManagesPriceListsAndExactTierPrices(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	tier := client.Create(factories.PackagingTier.Recycle(workspace))
	previous := client.Create(factories.PriceList.Recycle(workspace), func(list *models.PriceList) {
		list.Name = "AAA Anterior"
		list.IsDefault = true
	})
	lists := base + "/price-lists"
	form := map[string]any{"name": "Lista Mayorista", "currency": "USD", "show_prices": true, "is_default": true}
	client.WithoutRedirects().PostJSON(lists, form).AssertFound()
	list, err := model.Query[models.PriceList]().WhereEq("workspace_id", workspace.ID).WhereEq("is_default", true).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list.ID == previous.ID || list.Name != "Lista Mayorista" {
		t.Fatalf("unexpected default price list: %+v", list)
	}
	listURL := fmt.Sprintf("%s/%d", lists, list.ID)
	pricesURL := listURL + "/prices"
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)
	prop := fmt.Sprintf("prices.%d.0.unit_price_cents", tier.ProductID)
	client.Get(lists).AssertInertia("Admin/PriceLists")
	client.Get(listURL+"/edit").AssertInertia("Admin/PriceLists").AssertProp("list.currency", "USD")
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "5"}).AssertRedirectBack()
	client.Get(pricesURL).AssertInertia("Admin/Prices").AssertProp(prop, "500")
	client.PutJSON(priceURL, map[string]any{"unit_price": "10.000.000.000,01"}).AssertUnprocessable().AssertInvalid("unit_price")
	client.PutJSON(priceURL, map[string]any{}).AssertUnprocessable().AssertInvalid("unit_price")
	link := client.Create(factories.CatalogLink.Recycle(workspace), func(link *models.CatalogLink) {
		link.PriceListID = list.ID
	})
	client.Get(lists).AssertInertia("Admin/PriceLists").
		AssertProp("lists.0.priced_products_count", 0).AssertProp("lists.0.links_count", 0).
		AssertProp("lists.1.priced_products_count", 1).AssertProp("lists.1.links_count", 1)
	client.DeleteJSON(listURL).AssertUnprocessable().AssertInvalid("delete")

	form["currency"] = "ARS"
	client.PutJSON(listURL, form).AssertUnprocessable().AssertInvalid("currency")
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": nil}).AssertRedirectBack()
	client.Get(pricesURL).AssertInertia("Admin/Prices").AssertProp(prop, nil)
	client.PutJSON(listURL, form).AssertRedirect(pricesURL)
	client.Get(pricesURL).AssertInertia("Admin/Prices").AssertProp("list.currency", "ARS")
	if err := model.Delete(ctx, &link); err != nil {
		t.Fatal(err)
	}
	client.DeleteJSON(listURL).AssertRedirect(lists)
	client.Get(pricesURL).AssertNotFound()
}

// Prices are typed in major units ("266,80") and stored as exact int64
// cents; the first product photo (thumbnail when present) rides along.
func TestAdminPricesAcceptMajorUnitsAndFirstPhoto(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).
		For("product", product).State(factories.Units("Caja x12", 12, 1)))
	list := client.Create(factories.PriceList.Recycle(workspace))
	thumb := "products/first.webp"
	for _, image := range []models.ProductImage{
		{WorkspaceID: workspace.ID, ProductID: product.ID, StoragePath: "products/late.jpg", SortOrder: 2},
		{WorkspaceID: workspace.ID, ProductID: product.ID, StoragePath: "products/first.jpg", ThumbPath: &thumb, SortOrder: 1},
	} {
		row := image
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	// The handler resolves the thumbnail against the request host, which
	// the test client serves as example.com.
	photoURL := "http://example.com/storage/" + thumb
	pricesURL := fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)
	prop := fmt.Sprintf("prices.%d.0.unit_price_cents", product.ID)

	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "$ 850"}).AssertRedirectBack()
	client.Get(pricesURL).AssertInertia("Admin/Prices").AssertProp(prop, "85000").
		AssertProp(fmt.Sprintf("photos.%d", product.ID), photoURL)
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "1.23,45"}).
		AssertUnprocessable().AssertInvalid("unit_price")
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "10.000.000.000,01"}).
		AssertUnprocessable().AssertInvalid("unit_price")
	client.Get(pricesURL).AssertProp(prop, "85000")
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "5"}).AssertRedirectBack()
	client.Get(pricesURL).AssertProp(prop, "500")
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": ""}).AssertRedirectBack()
	client.Get(pricesURL).AssertProp(prop, nil)
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "10,00"}).AssertRedirectBack()
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": nil}).AssertRedirectBack()
	client.Get(pricesURL).AssertProp(prop, nil)
}

func TestAdminManagesExistingAccountMemberships(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	person := client.Create(factories.User, func(user *models.User) { user.Email = "rep@example.test" })
	members := base + "/members"
	form := map[string]any{"email": person.Email, "role": "rep", "active": true, "whatsapp_number": "+5491123456789"}
	client.PostJSON(members, form).AssertRedirect(members)
	member, err := model.Query[models.WorkspaceMember]().WhereEq("user_id", person.ID).WhereEq("workspace_id", workspace.ID).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	memberURL := fmt.Sprintf("%s/%d", members, member.ID)
	client.Get(members).AssertInertia("Admin/Members")
	client.Get(memberURL+"/edit").AssertInertia("Admin/Members").AssertProp("member.whatsapp_number", "5491123456789")
	client.PostJSON(members, form).AssertUnprocessable().AssertInvalid("email")
	client.PutJSON(memberURL, map[string]any{"role": "owner", "active": true, "whatsapp_number": "no"}).
		AssertUnprocessable().AssertInvalid("role", "whatsapp_number")

	adminMember, err := model.Query[models.WorkspaceMember]().WhereEq("workspace_id", workspace.ID).
		WhereEq("role", models.RoleAdmin).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.DeleteJSON(fmt.Sprintf("%s/%d", members, adminMember.ID)).AssertUnprocessable().AssertInvalid("delete")

	client.PutJSON(memberURL, map[string]any{"role": "admin", "active": false, "whatsapp_number": nil}).AssertRedirect(members)
	client.Get(memberURL+"/edit").AssertInertia("Admin/Members").AssertProp("member.role", "admin").
		AssertProp("member.active", false).AssertProp("member.whatsapp_number", nil)
	client.DeleteJSON(memberURL).AssertRedirect(members)
	client.Get(memberURL + "/edit").AssertNotFound()
}

func TestAdminCatalogDeniesRepsAndCrossWorkspaceReferences(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	repClient := client.ActingAs(rep.User)
	otherCategory := client.Create(factories.Category)
	otherTier := client.Create(factories.PackagingTier)
	otherProductURL := fmt.Sprintf("%s/products/%d", base, otherTier.ProductID)
	otherList := client.Create(factories.PriceList)
	otherMember := client.Create(factories.WorkspaceMember)
	list := client.Create(factories.PriceList.Recycle(workspace))

	repClient.Get(base + "/products").AssertForbidden()
	for _, resource := range []string{"categories", "products", "price-lists", "members"} {
		repClient.PostJSON(base+"/"+resource, map[string]any{}).AssertForbidden()
	}
	repClient.Get(fmt.Sprintf("/admin/%d/products", otherCategory.WorkspaceID)).AssertNotFound()
	client.NewBrowser().Get(base + "/products").AssertRedirect("/login")
	client.Get(fmt.Sprintf("/admin/%d/products", otherCategory.WorkspaceID)).AssertNotFound()
	client.Get(otherProductURL + "/edit").AssertNotFound()
	client.PutJSON(otherProductURL, map[string]any{}).AssertNotFound()
	client.DeleteJSON(fmt.Sprintf("%s/categories/%d", base, otherCategory.ID)).AssertNotFound()
	client.Get(fmt.Sprintf("%s/price-lists/%d/prices", base, otherList.ID)).AssertNotFound()
	client.Get(fmt.Sprintf("%s/members/%d/edit", base, otherMember.ID)).AssertNotFound()
	client.PutJSON(fmt.Sprintf("%s/price-lists/%d/prices/%d", base, list.ID, otherTier.ID), map[string]any{
		"unit_price": "12",
	}).AssertNotFound()
	client.PostJSON(base+"/products", map[string]any{
		"category_id": otherCategory.ID, "sku": "X", "name": "X", "stock_status": "in_stock", "active": true,
		"tiers": []map[string]any{{"label": "Unidad", "units_per_pack": 1, "min_packs": 1}},
	}).AssertUnprocessable().AssertInvalid("category_id")
}

func TestAdminProductIndexCarriesFirstThumbnail(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	makeProduct := func(sku, name string) models.Product {
		t.Helper()
		product := models.Product{
			WorkspaceID: workspace.ID, SKU: sku, Name: name,
			StockStatus: models.InStock, Active: true,
		}
		if err := model.Create(ctx, &product); err != nil {
			t.Fatal(err)
		}
		return product
	}
	makeImage := func(productID int64, storagePath string, thumbPath *string, sortOrder int64) {
		t.Helper()
		image := models.ProductImage{
			WorkspaceID: workspace.ID, ProductID: productID,
			StoragePath: storagePath, ThumbPath: thumbPath, SortOrder: sortOrder,
		}
		if err := model.Create(ctx, &image); err != nil {
			t.Fatal(err)
		}
	}

	makeProduct("SIN-FOTO", "Aaa sin foto")
	thumb := "products/first-thumb.webp"
	withThumb := makeProduct("CON-MINIATURA", "Bbb con miniatura")
	makeImage(withThumb.ID, "products/late.jpg", nil, 5)
	makeImage(withThumb.ID, "products/first.jpg", &thumb, 1)
	withoutThumb := makeProduct("SIN-MINIATURA", "Ccc sin miniatura")
	makeImage(withoutThumb.ID, "products/only.jpg", nil, 0)

	// The handler resolves URLs against the test request's host, while a
	// bare context falls back to the app URL; compare on the request host.
	thumbURL, err := storage.Use("public").URL(ctx, thumb)
	if err != nil {
		t.Fatal(err)
	}
	onlyURL, err := storage.Use("public").URL(ctx, "products/only.jpg")
	if err != nil {
		t.Fatal(err)
	}
	onTestHost := func(raw string) string {
		return "http://example.com" + raw[strings.Index(raw, "/storage/"):]
	}
	thumbURL, onlyURL = onTestHost(thumbURL), onTestHost(onlyURL)
	client.Get(base+"/products").AssertInertia("Admin/Products").
		AssertProp("products.data.0.thumb_url", nil).
		AssertProp("products.data.1.thumb_url", thumbURL).
		AssertProp("products.data.2.thumb_url", onlyURL)
}

// The index paginates by (name, id) within the workspace. Seeding names
// out of insertion order, with duplicates, pins the page-boundary order
// the (workspace_id, name, id) index serves: every page must continue
// the same deterministic sequence, and other workspaces stay invisible.
func TestAdminProductIndexPaginatesInNameOrderAcrossPages(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()

	makeProduct := func(wsID int64, sku, name string) models.Product {
		t.Helper()
		product := models.Product{
			WorkspaceID: wsID, SKU: sku, Name: name,
			StockStatus: models.InStock, Active: true,
		}
		if err := model.Create(ctx, &product); err != nil {
			t.Fatal(err)
		}
		return product
	}

	// 65 products inserted in reverse name order; names repeat in pairs
	// (i/2) so the id tiebreak decides within each pair.
	var want []models.Product
	for i := 64; i >= 0; i-- {
		name := fmt.Sprintf("Producto %02d", i/2)
		want = append(want, makeProduct(workspace.ID, fmt.Sprintf("SKU-%02d", i), name))
	}
	slices.SortStableFunc(want, func(a, b models.Product) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return cmp.Compare(a.ID, b.ID)
	})
	other := client.Create(factories.Workspace)
	makeProduct(other.ID, "AJENO-00", "Producto 00")
	makeProduct(other.ID, "AJENO-01", "Producto 99")

	pageSize := 30
	for offset := 0; offset < len(want); offset += pageSize {
		page := offset/pageSize + 1
		res := client.Get(fmt.Sprintf("%s/products?page=%d", base, page)).
			AssertInertia("Admin/Products")
		end := min(offset+pageSize, len(want))
		for i := offset; i < end; i++ {
			row := i - offset
			if got := res.Prop[int64](fmt.Sprintf("products.data.%d.id", row)); got != want[i].ID {
				t.Fatalf("page %d row %d: id = %d, want %d (%s)", page, row, got, want[i].ID, want[i].Name)
			}
			if got := res.Prop[string](fmt.Sprintf("products.data.%d.name", row)); got != want[i].Name {
				t.Fatalf("page %d row %d: name = %q, want %q", page, row, got, want[i].Name)
			}
		}
		res.AssertPropMissing(fmt.Sprintf("products.data.%d", end-offset))
	}
}

func TestAdminCreatesProductWithOptionalImage(t *testing.T) {
	client, workspace, _, base := importSetup(t)
	queued := queuetest.New(client)
	products := base + "/products"
	fields := func(sku string) url.Values {
		return url.Values{
			"sku": {sku}, "name": {"Taza"}, "description": {"Cerámica"},
			"stock_status": {"in_stock"}, "active": {"true"},
			"tiers[0][id]":             {"0"},
			"tiers[0][label]":          {"Unidad"},
			"tiers[0][units_per_pack]": {"1"},
			"tiers[0][min_packs]":      {"1"},
		}
	}
	ctx := client.Context()

	client.Upload(products, fields("TAZA-IMG"),
		webtest.FakeImage("image", "foto.png", 1200, 900)).AssertRedirect(products)
	product, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).
		WhereEq("sku", "TAZA-IMG").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	image, err := model.Query[models.ProductImage]().WhereEq("product_id", product.ID).Sole(ctx)
	if err != nil {
		t.Fatalf("image on created product: %v", err)
	}
	pushed := queued.Pushed[productimages.OptimizeProductImage]()
	if len(pushed) != 1 {
		t.Fatalf("pushed %d optimize jobs, want 1", len(pushed))
	}
	client.Attempt(productimages.OptimizeProductImage{
		WorkspaceID: workspace.ID, ProductImageID: pushed[0].Job.ProductImageID,
	}).AssertSucceeded()
	thumb, err := model.Find[models.ProductImage](ctx, image.ID)
	if err != nil {
		t.Fatal(err)
	}
	if thumb.ThumbPath == nil {
		t.Fatal("thumb_path not set after optimize job")
	}

	client.Upload(products, fields("TAZA-SIN-FOTO")).AssertRedirect(products)
	plain, err := model.Query[models.Product]().WhereEq("sku", "TAZA-SIN-FOTO").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count, err := model.Query[models.ProductImage]().WhereEq("product_id", plain.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("images on imageless product = %d, want 0", count)
	}

	client.From(products+"/create").Upload(products, fields("TAZA-MALA"),
		webtest.File{Field: "image", Name: "foto.png", Content: []byte("no es imagen")}).
		AssertInertia("Admin/ProductEditor").
		AssertProp("errors.image", "The image field must be an image.")
	if _, err := model.Query[models.Product]().WhereEq("sku", "TAZA-MALA").First(ctx); err == nil {
		t.Fatal("product with invalid image was created")
	}
}

// The product editor loads in one three-branch UNION ALL statement
// (product+tiers, categories, images) instead of three trips. Seeded
// rows are inserted out of editor order on purpose: the union reads in
// no relied-on order, so the handler's Go sorts must restore it.
func TestAdminProductEditorLoadsInOneStatement(t *testing.T) {
	client, stop, start := newClientWithQueryLog(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	adminClient := client.ActingAs(admin.User)
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	makeCategory := func(name, slug string) models.Category {
		category := models.Category{WorkspaceID: workspace.ID, Name: name, Slug: slug}
		if err := model.Create(ctx, &category); err != nil {
			t.Fatal(err)
		}
		return category
	}
	makeCategory("Zeta", "zeta")
	alpha := makeCategory("Alpha", "alpha")

	product := models.Product{
		WorkspaceID: workspace.ID, CategoryID: &alpha.ID, SKU: "TAZA-1", Name: "Taza",
		StockStatus: models.InStock, Active: true,
	}
	if err := model.Create(ctx, &product); err != nil {
		t.Fatal(err)
	}
	makeTier := func(label string, sortOrder int64) models.PackagingTier {
		tier := models.PackagingTier{
			WorkspaceID: workspace.ID, ProductID: product.ID, Label: label,
			UnitsPerPack: 1, MinPacks: 1, SortOrder: sortOrder,
		}
		if err := model.Create(ctx, &tier); err != nil {
			t.Fatal(err)
		}
		return tier
	}
	bulto := makeTier("Bulto", 2)
	unidad := makeTier("Unidad", 1)

	thumb := "products/first-thumb.webp"
	makeImage := func(storagePath string, thumbPath *string, sortOrder int64) models.ProductImage {
		image := models.ProductImage{
			WorkspaceID: workspace.ID, ProductID: product.ID, StoragePath: storagePath,
			ThumbPath: thumbPath, SortOrder: sortOrder,
		}
		if err := model.Create(ctx, &image); err != nil {
			t.Fatal(err)
		}
		return image
	}
	late := makeImage("products/late.jpg", nil, 5)
	cover := makeImage("products/first.jpg", &thumb, 1)

	// ResolveAdmin's auth lookups precede the load and are excluded:
	// exactly one statement reads each editor table, and it is the
	// three-branch union.
	assertOneUnion := func(queries []string) {
		t.Helper()
		unions := 0
		for _, q := range queries {
			if strings.Contains(strings.ToLower(q), "union all") {
				unions++
			}
		}
		if unions != 1 {
			t.Fatalf("editor load ran %d union statements, want 1\nqueries:\n%s", unions, strings.Join(queries, "\n"))
		}
		for _, table := range []string{"products", "categories", "product_images"} {
			if got := countTableSelects(queries, table); got != 1 {
				t.Fatalf("editor load read %s in %d statements, want 1\nqueries:\n%s", table, got, strings.Join(queries, "\n"))
			}
		}
	}

	start()
	adminClient.Get(fmt.Sprintf("%s/products/%d/edit", base, product.ID)).
		AssertInertia("Admin/ProductEditor").
		AssertProp("product.id", product.ID).
		AssertProp("product.packaging_tiers.0.id", unidad.ID).
		AssertProp("product.packaging_tiers.1.id", bulto.ID).
		AssertProp("categories.0.name", "Alpha").
		AssertProp("categories.1.name", "Zeta").
		AssertProp("images.0.id", cover.ID).
		AssertProp("images.0.thumb_url", "http://example.com/storage/"+thumb).
		AssertProp("images.1.id", late.ID).
		AssertProp("images.1.url", "http://example.com/storage/products/late.jpg")
	assertOneUnion(stop())

	// A tierless, imageless product still loads in the one statement,
	// with empty (non-null) tier and image lists.
	plain := models.Product{
		WorkspaceID: workspace.ID, SKU: "SIN-TIERS", Name: "Simple",
		StockStatus: models.InStock, Active: true,
	}
	if err := model.Create(ctx, &plain); err != nil {
		t.Fatal(err)
	}
	start()
	adminClient.Get(fmt.Sprintf("%s/products/%d/edit", base, plain.ID)).
		AssertInertia("Admin/ProductEditor").
		AssertProp("categories.0.name", "Alpha").
		AssertPropMissing("product.packaging_tiers.0").
		AssertPropMissing("images.0")
	assertOneUnion(stop())
}

func adminCatalog(t *testing.T) (*laraveltest.Client, models.Workspace, string) {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	return client.ActingAs(admin.User), workspace, fmt.Sprintf("/admin/%d", workspace.ID)
}
