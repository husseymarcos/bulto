package feature_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/catalogimport"
	"app/database/factories"
	"app/internal/spreadsheet"
	"app/models"
)

const firstSheet = "sku;nombre;categoria;presentacion;unidades;precio;precio_pack\n" +
	"FOC-1;Foco;Iluminación;Unidad;1;10,00;\n" +
	"FOC-1;Foco;Iluminación;Pack x60;60;;1.000,00\n" +
	"CAB-1;Cable;Accesorios;Unidad;1;5,00;\n" +
	"VIEJO;Ya no viene;Accesorios;Unidad;1;1,00;\n"

func uploadReview(client *laraveltest.Client, base string, listID int64, sheet string) *webtest.Response {
	return client.From(base+"/imports").Upload(base+"/import-reviews", url.Values{"price_list_id": {fmt.Sprint(listID)}},
		webtest.File{Field: "file", Name: "precios.csv", Content: []byte(sheet)})
}

func soleReview(t *testing.T, client *laraveltest.Client) models.ImportReview {
	t.Helper()
	review, err := model.Query[models.ImportReview]().Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func activeSKUs(t *testing.T, client *laraveltest.Client) []string {
	t.Helper()
	products, err := model.Query[models.Product]().WhereEq("active", true).OrderBy("sku").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	var skus []string
	for _, product := range products {
		skus = append(skus, product.SKU)
	}
	return skus
}

func TestImportReviewShowsTheChangesBeforeMakingThem(t *testing.T) {
	client, workspace, admin, base := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	runImport(t, client, workspace, admin, list, "imports/antes.csv", []byte(firstSheet))
	queued := queuetest.New(client)

	uploadReview(client, base, list.ID, "sku;nombre;categoria;presentacion;unidades;precio;precio_pack\n"+
		"CAB-1;Cable;Accesorios;Unidad;1;5,50;\n"+
		"FOC-1;Foco;Iluminación;Unidad;1;10,00;\n"+
		"FOC-1;Foco;Iluminación;Pack x60;60;;1.800,00\n"+
		"NUE-1;Nuevo;Láser;Unidad;1;7,00;\n"+
		"MAL-1;Malo;Láser;Unidad;1;gratis;\n")
	review := soleReview(t, client)
	summary, err := catalogimport.Summarize(client.Context(), review)
	if err != nil {
		t.Fatal(err)
	}
	reviewURL := fmt.Sprintf("%s/import-reviews/%d", base, review.ID)
	client.Get(reviewURL).AssertInertia("Admin/ImportReview").
		AssertProp("summary.products", 3).
		AssertProp("summary.new_products", 1).
		AssertProp("summary.price_changes.count", 2).
		AssertProp("summary.price_changes.rows.0.sku", "FOC-1").
		AssertProp("summary.price_changes.rows.0.from.pack_price_cents", "100000").
		AssertProp("summary.price_changes.rows.0.to.pack_price_cents", "180000").
		AssertProp("summary.price_changes.rows.1.permille", 100).
		AssertProp("summary.missing.count", 1).
		AssertProp("summary.missing.rows.0.sku", "VIEJO").
		AssertProp("summary.rejected.rows.0.row", 6).
		AssertProp("summary.version", summary.Version)
	if got := activeSKUs(t, client); !slices.Equal(got, []string{"CAB-1", "FOC-1", "VIEJO"}) {
		t.Fatalf("looking at the review changed the catalog: %v", got)
	}

	confirm := map[string]any{"review_id": review.ID, "version": summary.Version, "hide_missing": true}
	client.PostJSON(base+"/imports", confirm).AssertRedirect(base + "/imports")
	client.PostJSON(base+"/imports", confirm).AssertRedirect(base + "/imports")
	client.Get(reviewURL).AssertNotFound()
	pushed := queued.Pushed[catalogimport.ImportCatalog]()
	if len(pushed) != 1 {
		t.Fatalf("pushed %d import jobs, want 1 for a double tap", len(pushed))
	}
	// A product added after confirmation was not listed as missing and must stay active.
	client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "RECIEN"; p.Active = true })
	client.Attempt(pushed[0].Job).AssertSucceeded()
	if got := activeSKUs(t, client); !slices.Equal(got, []string{"CAB-1", "FOC-1", "NUE-1", "RECIEN"}) {
		t.Fatalf("active products = %v, want VIEJO hidden and RECIEN kept", got)
	}
}

func TestImportReviewRejectsStaleVersionAndShowsResizedPackDrops(t *testing.T) {
	client, workspace, admin, base := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.Name = "Mayorista"; l.Currency = "USD" })
	otherList := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.Name = "Minorista"; l.Currency = "ARS" })
	runImport(t, client, workspace, admin, list, "imports/antes.csv", []byte(firstSheet))
	runImport(t, client, workspace, admin, otherList, "imports/other.csv", []byte("sku;nombre;presentacion;unidades;precio_pack\nFOC-1;Foco;Pack x60;60;2.000,00\n"))
	queued := queuetest.New(client)

	// Resizing Pack x60 to 30 units without a price drops the closed pack price in both lists.
	uploadReview(client, base, list.ID, "sku;nombre;presentacion;unidades\nFOC-1;Foco;Pack x60;30\n")
	review := soleReview(t, client)
	summary, err := catalogimport.Summarize(client.Context(), review)
	if err != nil {
		t.Fatal(err)
	}
	reviewURL := fmt.Sprintf("%s/import-reviews/%d", base, review.ID)
	client.Get(reviewURL).AssertInertia("Admin/ImportReview").
		AssertProp("summary.price_changes.count", 2).
		AssertProp("summary.price_changes.rows.0.list.name", "Minorista").
		AssertProp("summary.price_changes.rows.0.list.currency", "ARS").
		AssertProp("summary.price_changes.rows.0.from.pack_price_cents", "200000").
		AssertProp("summary.price_changes.rows.0.to.pack_price_cents", nil).
		AssertProp("summary.price_changes.rows.1.list", nil).
		AssertProp("summary.price_changes.rows.1.from.pack_price_cents", "100000").
		AssertProp("summary.price_changes.rows.1.to.pack_price_cents", nil)

	// Moving the catalog invalidates the version the member saw.
	client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "TARDE"; p.Active = true })
	client.From(reviewURL).PostJSON(base+"/imports", map[string]any{
		"review_id": review.ID, "version": summary.Version, "hide_missing": true,
	}).AssertInvalid("version")
	if len(queued.Pushed[catalogimport.ImportCatalog]()) != 0 {
		t.Fatal("stale confirmation queued an import")
	}
	soleReview(t, client)
}

func TestImportKeepsMissingProductsUnlessAsked(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	runImport(t, client, workspace, admin, list, "imports/a.csv", []byte(firstSheet))
	runImport(t, client, workspace, admin, list, "imports/b.csv", []byte("sku;nombre\nCAB-1;Cable\n"))
	if got := activeSKUs(t, client); !slices.Equal(got, []string{"CAB-1", "FOC-1", "VIEJO"}) {
		t.Fatalf("active products = %v, want all three", got)
	}
}

func TestImportOrdersCategoriesAsTheSheet(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	runImport(t, client, workspace, admin, list, "imports/a.csv", []byte(firstSheet))
	categories, err := model.Query[models.Category]().OrderBy("sort_order").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 2 || categories[0].Name != "Iluminación" || categories[1].Name != "Accesorios" {
		t.Fatalf("categories = %+v, want the sheet's order", categories)
	}
}

func TestImportReviewRefusesUnreadableFilesAndOtherPeoplesReviews(t *testing.T) {
	client, workspace, _, base := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	foreignList := client.Create(factories.PriceList)
	uploadReview(client, base, list.ID, "precio\n10\n").AssertInvalid("file")
	uploadReview(client, base, foreignList.ID, firstSheet).AssertInvalid("price_list_id")

	uploadReview(client, base, list.ID, firstSheet)
	old := soleReview(t, client)
	uploadReview(client, base, list.ID, firstSheet)
	review := soleReview(t, client)
	if review.ID == old.ID {
		t.Fatal("the second upload left the first review in place")
	}
	if exists, err := storage.Exists(client.Context(), old.StoragePath); err != nil || exists {
		t.Fatalf("the replaced file is still stored (%v)", err)
	}

	stranger := client.Create(factories.WorkspaceMember.State(factories.Admin))
	other := client.NewBrowser().ActingAs(stranger.User)
	otherBase := fmt.Sprintf("/admin/%d", stranger.WorkspaceID)
	other.Get(fmt.Sprintf("%s/import-reviews/%d", otherBase, review.ID)).AssertNotFound()
	other.PostJSON(otherBase+"/imports", map[string]any{"review_id": review.ID, "version": "any"}).
		AssertRedirect(otherBase + "/imports")
	soleReview(t, client)

	client.DeleteJSON(fmt.Sprintf("%s/import-reviews/%d", base, review.ID)).AssertRedirect(base + "/imports")
	if exists, err := storage.Exists(client.Context(), review.StoragePath); err != nil || exists {
		t.Fatalf("the discarded file is still stored (%v)", err)
	}
}

// What the review promises must be what the import does, row by row.
func TestImportReviewAgreesWithTheImport(t *testing.T) {
	client, workspace, admin, base := importSetup(t)
	ctx := client.Context()
	list := client.Create(factories.PriceList.Recycle(workspace))
	other := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.Name = "Minorista" })
	runImport(t, client, workspace, admin, list, "imports/antes.csv", []byte(firstSheet))
	runImport(t, client, workspace, admin, other, "imports/otra.csv", []byte("sku;nombre;presentacion;unidades;precio_pack\nFOC-1;Foco;Pack x60;60;2.000,00\n"))

	sheet := "sku;nombre;categoria;presentacion;unidades;precio;precio_pack\n" +
		"CAB-1;Cable;-;Unidad;1;5,50;\n" + // no usable category
		"VIEJO;Ya no viene;Accesorios;Unidad;1;20.000.000.000,00;\n" + // over the maximum
		"NUE-0;Nunca entra;-;Unidad;1;3,00;\n" +
		"MAL-1;Malo;Accesorios;Unidad;1;gratis;\n" +
		"FOC-1;Foco;Iluminación;Pack x60;30;;\n" + // resized there and back, so the closed prices go
		"FOC-1;Foco nuevo;Iluminación;Pack x60;60;;\n" +
		"FOC-1;Foco nuevo;Iluminación;Unidad;1;11,00;\n" +
		"FOC-1;Foco nuevo;Iluminación;Unidad;1;12,00;\n" + // the last row wins
		"FOC-1;Foco nuevo;Iluminación;Caja;12;;100,00\n" + // a price it did not have
		"NUE-1;Nuevo;Láser;Unidad;1;7,00;\n"
	uploadReview(client, base, list.ID, sheet)
	summary, err := catalogimport.Summarize(ctx, soleReview(t, client))
	if err != nil {
		t.Fatal(err)
	}

	type key struct{ sku, tier, list string }
	prices := func() map[key]catalogimport.Price {
		t.Helper()
		items, err := model.Query[models.PriceListItem]().With("price_list").With("packaging_tier.product").Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[key]catalogimport.Price{}
		for _, item := range items {
			tier := item.PackagingTier
			name := ""
			if item.PriceListID != list.ID {
				name = item.PriceList.Name
			}
			out[key{tier.Product.SKU, tier.Label, name}] = catalogimport.Price{
				UnitsPerPack: tier.UnitsPerPack, UnitPriceCents: item.UnitPriceCents, PackPriceCents: item.PackPriceCents,
			}
		}
		return out
	}
	same := func(a, b catalogimport.Price) bool { return jsonOf(t, a) == jsonOf(t, b) }

	before := prices()
	imp := runImport(t, client, workspace, admin, list, "imports/despues.csv", []byte(sheet))
	after := prices()

	if fmt.Sprint(rowsOf(summary.Rejected.Rows)) != fmt.Sprint(rowsOf(imp.Errors.V)) || len(imp.Errors.V) != 4 {
		t.Fatalf("the review rejects %+v, the import %+v", summary.Rejected.Rows, imp.Errors.V)
	}
	promised := map[key]catalogimport.PriceChange{}
	for _, change := range summary.PriceChanges.Rows {
		name := ""
		if change.List != nil {
			name = change.List.Name
		}
		promised[key{change.SKU, change.Tier, name}] = change
	}
	if len(promised) != 3 || summary.PriceChanges.Count != 3 {
		t.Fatalf("price changes = %+v, want both closed prices dropped and one new unit price", summary.PriceChanges)
	}
	for k, was := range before {
		change, listed := promised[k]
		if !listed {
			if !same(was, after[k]) {
				t.Errorf("%v went from %+v to %+v and the review did not say so", k, was, after[k])
			}
			continue
		}
		if !same(change.From, was) || !same(change.To, after[k]) {
			t.Errorf("%v: the review said %+v, the import went from %+v to %+v", k, change, was, after[k])
		}
	}
	if summary.NewProducts != 1 || summary.NewPrices != 1 || summary.Products != 2 {
		t.Errorf("summary = %+v, want one new product and one new price over two products", summary)
	}
}

func jsonOf(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// rowsOf orders rejections by row, since the import lists what it could not read first.
func rowsOf(errs []spreadsheet.RowError) []spreadsheet.RowError {
	return slices.SortedFunc(slices.Values(errs), func(a, b spreadsheet.RowError) int { return cmp.Compare(a.Row, b.Row) })
}
