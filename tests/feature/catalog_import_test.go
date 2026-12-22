package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"

	"github.com/gen2brain/webp"
	"github.com/xuri/excelize/v2"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/catalogimport"
	"app/database/factories"
	"app/database/migrations"
	"app/internal/spreadsheet"
	"app/models"
	"app/productimages"
	"app/tests"
)

const importCSV = "sku,name,category,stock_status,active,tier_label,units_per_pack,min_packs,price\n" +
	"TAZA-12,Taza,Bazar,in_stock,true,Unidad,1,1,\"1.234,56\"\n" +
	"TAZA-12,Taza,Bazar,in_stock,true,Caja x12,12,2,\"13.500,00\"\n" +
	"BAD-1,,Bazar,in_stock,true,Unidad,1,1,\"10,00\"\n" +
	"VASO-1,Vaso,Bazar,in_stock,true,Unidad,1,1,no-es-precio\n" +
	"PLATO-1,Plato,Menaje,low_stock,false,Unidad,1,1,\"1,234.56\"\n"

func importSetup(t *testing.T) (*laraveltest.Client, models.Workspace, models.WorkspaceMember, string) {
	t.Helper()
	client := tests.New(t, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	return client.ActingAs(admin.User), workspace, admin, fmt.Sprintf("/admin/%d", workspace.ID)
}

func TestImportUploadQueuesTheJob(t *testing.T) {
	client, workspace, _, base := importSetup(t)
	queued := queuetest.New(client)
	list := client.Create(factories.PriceList.Recycle(workspace))

	client.Upload(base+"/imports", url.Values{"price_list_id": {fmt.Sprint(list.ID)}},
		webtest.File{Field: "file", Name: "precios.csv", Content: []byte(importCSV)}).
		AssertRedirect(base + "/imports")

	pushed := queued.Pushed[catalogimport.ImportCatalog]()
	if len(pushed) != 1 {
		t.Fatalf("pushed %d import jobs, want 1", len(pushed))
	}
	imp, err := model.Find[models.CatalogImport](client.Context(), pushed[0].Job.ImportID)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Status != models.ImportQueued || imp.PriceListID != list.ID {
		t.Fatalf("import = %+v", imp)
	}
}

func TestImportJobAppliesValidRowsAndReportsRowErrors(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	imp := runImport(t, client, workspace, admin, list, "imports/precios.csv", []byte(importCSV))

	if imp.Status != models.ImportCompleted || imp.TotalRows != 5 || imp.ImportedRows != 3 || imp.FailedRows != 2 {
		t.Fatalf("import outcome = %+v, want completed 3/5", imp)
	}
	if len(imp.Errors.V) != 2 || imp.Errors.V[0].Row != 4 || imp.Errors.V[1].Row != 5 {
		t.Fatalf("row errors = %+v, want rows 4 and 5", imp.Errors.V)
	}
	ctx := client.Context()
	product, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).
		WhereEq("sku", "TAZA-12").With("packaging_tiers").With("category").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if product.Category == nil || product.Category.Slug != "bazar" {
		t.Fatalf("category = %+v, want slug bazar", product.Category)
	}
	if len(product.PackagingTiers) != 2 {
		t.Fatalf("tiers = %d, want 2", len(product.PackagingTiers))
	}
	var unidad models.PackagingTier
	for _, tier := range product.PackagingTiers {
		if tier.Label == "Unidad" {
			unidad = tier
		}
	}
	cents := priceCents(t, client, workspace, list.ID)
	unidadCents, ok := cents[unidad.ID]
	if !ok {
		t.Fatalf("unidad price missing for tier %d, want 123456", unidad.ID)
	}
	if unidadCents != 123456 {
		t.Fatalf("unidad price = %d, want 123456", unidadCents)
	}
	plato, err := model.Query[models.Product]().WhereEq("sku", "PLATO-1").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	platoTier, err := model.Query[models.PackagingTier]().WhereEq("product_id", plato.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	platoCents, ok := cents[platoTier.ID]
	if !ok {
		t.Fatalf("plato price missing for tier %d, want 123456 (US format)", platoTier.ID)
	}
	if platoCents != 123456 {
		t.Fatalf("plato price = %d, want 123456 (US format)", platoCents)
	}
}

func TestReimportUpdatesSKUsWithoutBreakingLinks(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	runImport(t, client, workspace, admin, list, "imports/precios.csv", []byte(importCSV))
	ctx := client.Context()
	product, err := model.Query[models.Product]().WhereEq("sku", "TAZA-12").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: admin.ID, PriceListID: list.ID,
		Token: "import-test-token", Title: "Cliente", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: workspace.ID, CatalogLinkID: link.ID, ProductID: product.ID,
	}); err != nil {
		t.Fatal(err)
	}

	updated := "sku,name,price\nTAZA-12,Taza grande,\"2.000,00\"\n"
	runImport(t, client, workspace, admin, list, "imports/precios2.csv", []byte(updated))

	same, err := model.Query[models.Product]().WhereEq("sku", "TAZA-12").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if same.ID != product.ID || same.Name != "Taza grande" {
		t.Fatalf("reimported product = %+v, want same ID renamed", same)
	}
	unidad, err := model.Query[models.PackagingTier]().WhereEq("product_id", product.ID).
		WhereEq("label", "Unidad").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	updatedCents, ok := priceCents(t, client, workspace, list.ID)[unidad.ID]
	if !ok {
		t.Fatal("updated price missing for unidad tier, want 200000")
	}
	if updatedCents != 200000 {
		t.Fatalf("updated price = %d, want 200000", updatedCents)
	}
	linked, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("catalog_link_id", link.ID).WhereEq("product_id", product.ID).Exists(ctx)
	if err != nil || !linked {
		t.Fatalf("link product intact = %v, err %v", linked, err)
	}
}

func TestImportJobReadsExcel(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	f := excelize.NewFile()
	defer f.Close()
	headers := []string{"sku", "name", "price"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue("Sheet1", cell, h)
	}
	_ = f.SetCellValue("Sheet1", "A2", "LED-9W")
	_ = f.SetCellValue("Sheet1", "B2", "Lámpara LED")
	_ = f.SetCellValue("Sheet1", "C2", "1.234,56")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	runImport(t, client, workspace, admin, list, "imports/lista.xlsx", buf.Bytes())
	if _, err := model.Query[models.Product]().WhereEq("sku", "LED-9W").Sole(client.Context()); err != nil {
		t.Fatalf("excel product missing: %v", err)
	}
}

func TestProductImageUploadGeneratesWebPVariants(t *testing.T) {
	client, workspace, _, base := importSetup(t)
	queued := queuetest.New(client)
	product := client.Create(factories.Product.Recycle(workspace))

	client.Upload(fmt.Sprintf("%s/products/%d", base, product.ID), url.Values{
		"_method": {"PUT"}, "sku": {product.SKU}, "name": {product.Name},
		"stock_status": {"in_stock"}, "active": {"1"},
		"tiers[0][id]": {"0"}, "tiers[0][label]": {"Unidad"},
		"tiers[0][units_per_pack]": {"1"}, "tiers[0][min_packs]": {"1"},
	}, webtest.FakeImage("image", "foto.png", 1200, 900)).
		AssertRedirect(base + "/products")

	pushed := queued.Pushed[productimages.OptimizeProductImage]()
	if len(pushed) != 1 {
		t.Fatalf("pushed %d optimize jobs, want 1", len(pushed))
	}
	ctx := client.Context()
	client.Attempt(productimages.OptimizeProductImage{
		WorkspaceID: workspace.ID, ProductImageID: pushed[0].Job.ProductImageID,
	}).AssertSucceeded()
	row, err := model.Find[models.ProductImage](ctx, pushed[0].Job.ProductImageID)
	if err != nil {
		t.Fatal(err)
	}
	if row.ThumbPath == nil {
		t.Fatal("thumb_path not set after optimize job")
	}
	data, err := storage.Use("public").Get(ctx, *row.ThumbPath)
	if err != nil {
		t.Fatal(err)
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("thumb is not valid WebP: %v", err)
	}
	if got := img.Bounds().Dx(); got != 800 {
		t.Fatalf("thumb width = %d, want 800", got)
	}
}

func TestImportJobFailsWhenImporterIsDemoted(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	ctx := client.Context()
	if err := storage.Put(ctx, "imports/demoted.csv", []byte(importCSV)); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: "imports/demoted.csv", Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	// The admin who queued the import is a rep by the time the job runs.
	if err := model.Update(ctx, &admin, db.Values{"role": models.RoleRep}); err != nil {
		t.Fatal(err)
	}
	client.Attempt(catalogimport.ImportCatalog{ImportID: imp.ID}).AssertSucceeded()

	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ImportFailed {
		t.Fatalf("import status = %s, want failed (errors %+v)", got.Status, got.Errors.V)
	}
	count, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("products written = %d, want 0 for a demoted importer", count)
	}
}

func TestImportUploadRejectsRep(t *testing.T) {
	client, workspace, _, base := importSetup(t)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	client.ActingAs(rep.User).Upload(base+"/imports",
		url.Values{"price_list_id": {fmt.Sprint(list.ID)}},
		webtest.File{Field: "file", Name: "precios.csv", Content: []byte(importCSV)}).
		AssertForbidden()
}

// TestImportJobCanceledContextReturnsCanceled runs the import with an
// already-canceled context: the job must surface the cancellation
// itself so the worker can retry or drop the attempt, instead of
// turning it into per-row errors or a completed import.
func TestImportJobCanceledContextReturnsCanceled(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	ctx := client.Context()
	if err := storage.Put(ctx, "imports/canceled.csv", []byte(importCSV)); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "canceled.csv", StoragePath: "imports/canceled.csv", Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	err := catalogimport.ImportCatalog{ImportID: imp.ID}.Handle(canceled)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Handle with canceled context = %v, want context.Canceled", err)
	}
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ImportQueued {
		t.Fatalf("import status = %s, want queued (errors %+v)", got.Status, got.Errors.V)
	}
	if len(got.Errors.V) != 0 {
		t.Fatalf("row errors = %+v, want none fabricated from the cancellation", got.Errors.V)
	}
	count, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("products written = %d, want 0 for a canceled import", count)
	}
}

// TestOptimizeProductImageCorruptBytesFailPermanently feeds the image
// job bytes no decoder can read. Retrying can never fix corrupt
// uploads, so the attempt must fail permanently (queue.Fail) instead
// of bouncing back to the queue, and no variants are recorded.
func TestOptimizeProductImageCorruptBytesFailPermanently(t *testing.T) {
	client, workspace, _, _ := importSetup(t)
	ctx := client.Context()
	product := client.Create(factories.Product.Recycle(workspace))
	row := client.Create(factories.ProductImage.Recycle(workspace).For("product", product),
		func(img *models.ProductImage) { img.StoragePath = "products/corrupt.jpg" })
	if err := storage.Use("public").Put(ctx, "products/corrupt.jpg", []byte("this is not an image at all")); err != nil {
		t.Fatal(err)
	}
	result := client.Attempt(productimages.OptimizeProductImage{WorkspaceID: workspace.ID, ProductImageID: row.ID})
	if result.Outcome != queue.Failed {
		t.Fatalf("outcome = %v, want failed (err %v)", result.Outcome, result.Err)
	}
	if result.Retryable {
		t.Fatalf("corrupt image failure is retryable (err %v), want permanent queue.Fail", result.Err)
	}
	got, err := model.Find[models.ProductImage](ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ThumbPath != nil {
		t.Fatalf("thumb_path = %s, want unset for a corrupt original", *got.ThumbPath)
	}
}

func runImport(t *testing.T, client *laraveltest.Client, workspace models.Workspace,
	admin models.WorkspaceMember, list models.PriceList, storagePath string, content []byte) models.CatalogImport {
	t.Helper()
	ctx := client.Context()
	if err := storage.Put(ctx, storagePath, content); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: storagePath, StoragePath: storagePath, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	client.Attempt(catalogimport.ImportCatalog{ImportID: imp.ID}).AssertSucceeded()
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func priceCents(t *testing.T, client *laraveltest.Client, workspace models.Workspace, listID int64) map[int64]int64 {
	t.Helper()
	items, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", workspace.ID).WhereEq("price_list_id", listID).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("priceCents: no price list items for list, want at least one row")
	}
	out := map[int64]int64{}
	for _, item := range items {
		out[item.PackagingTierID] = item.UnitPriceCents
	}
	return out
}

func TestAnImportWhoseJobGaveUpStopsWaiting(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	ctx := client.Context()
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "lista.csv", StoragePath: "imports/lista.csv", Status: models.ImportRunning, ImportedRows: 1000,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	if err := (catalogimport.ImportCatalog{ImportID: imp.ID}).Failed(ctx, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ImportFailed || got.ImportedRows != 1000 || len(got.Errors.V) != 1 {
		t.Fatalf("import = %+v, want failed, keeping its 1000 rows and one reason", got)
	}
}

func TestRowsTheCatalogRejectsAreExplainedInSpanish(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	imp := runImport(t, client, workspace, admin, list, "imports/rechazos.csv",
		[]byte("sku;name;category;price\nA-1;Taza;!!!;1,00\nB-2;Vaso;Bazar;20.000.000.000\n"))
	want := []spreadsheet.RowError{
		{Row: 2, SKU: "A-1", Message: `la categoría "!!!" necesita letras o números.`},
		{Row: 3, SKU: "B-2", Message: "el precio supera el máximo permitido."},
	}
	if !slices.Equal(imp.Errors.V, want) {
		t.Fatalf("errors = %+v, want %+v", imp.Errors.V, want)
	}
}

func TestStoredImportErrorsAreReworded(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	ctx := client.Context()
	english := []string{
		"sku is required", `missing required column "name"`, `price "a\"b": not a number`,
		`pack count "1,5" must be a whole number between 1 and 2147483647`,
		"catalogwrite: price over maximum", "algo que nadie previó",
	}
	want := []string{
		"falta el SKU.", `Falta la columna "nombre".`, `el precio "a\"b" no es válido. Usá, por ejemplo, 1.234,56.`,
		`"1,5" no es una cantidad válida. Usá un número entero desde 1.`,
		"el precio supera el máximo permitido.", "algo que nadie previó",
	}
	var stored []spreadsheet.RowError
	for i, message := range english {
		stored = append(stored, spreadsheet.RowError{Row: int64(i), SKU: "A-1", Message: message})
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "vieja.csv", StoragePath: "imports/vieja.csv", Status: models.ImportCompleted, Errors: db.NewJSON(stored),
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations.All {
		if migration.Name == "2026_12_22_100000_word_catalog_import_errors_in_spanish" {
			if err := migration.Run(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, rowErr := range got.Errors.V {
		if rowErr.Message != want[i] || rowErr.Row != int64(i) || rowErr.SKU != "A-1" {
			t.Errorf("error %d = %+v, want message %q", i, rowErr, want[i])
		}
	}
	if len(got.Errors.V) != len(want) {
		t.Fatalf("errors = %d, want %d", len(got.Errors.V), len(want))
	}
}
