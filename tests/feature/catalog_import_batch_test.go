package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

// Chunked import must keep per-row isolation across chunk boundaries:
// a row that fails after earlier steps (here on an unusable category)
// writes nothing, later rows for the same SKU still succeed, and a
// product created in an earlier chunk is preloaded and updated by a
// later chunk.
func TestImportJobChunksPreserveRowErrorsAcrossBoundaries(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))

	var b strings.Builder
	b.WriteString("sku,name,category,tier_label,units_per_pack,min_packs,price\n")
	rows := 0
	add := func(line string) {
		b.WriteString(line + "\n")
		rows++
	}
	// First row fails on its category; a later row for the same SKU works.
	add("FIRSTBAD,Primero,!!!,Unidad,1,1,\"9,99\"")
	for i := 2; i <= 1010; i++ {
		sku := fmt.Sprintf("SKU-%04d", i)
		name := fmt.Sprintf("Producto %d", i)
		category := "Bazar"
		if i%2 == 0 {
			category = "Menaje"
		}
		line := fmt.Sprintf("%s,%s,%s,Unidad,1,1,\"10,00\"", sku, name, category)
		switch i {
		case 10:
			line = "SKU-010,Producto 10,Bazar,Unidad,1,1,\"10,00\""
		case 20:
			line = "SKU-DUP,Duplicado,Bazar,Unidad,1,1,\"1,00\""
		case 21:
			line = "SKU-DUP,Duplicado,Bazar,Caja x12,12,1,\"2,00\""
		case 22:
			line = "SKU-DUP,Duplicado,Bazar,Unidad,1,1,\"3,00\""
		case 1000:
			// Last row of the first chunk still fails on its category.
			line = "BOUNDARY,En el borde,!!!,Unidad,1,1,\"9,99\""
		case 1001:
			// First row of the next chunk adds a tier to SKU-010.
			line = "SKU-010,Producto 10,Bazar,Caja x12,12,1,\"55,00\""
		}
		add(line)
	}
	add("FIRSTBAD,Primero,Bazar,Unidad,1,1,\"7,00\"")

	imp := runImport(t, client, workspace, admin, list, "imports/chunked.csv", []byte(b.String()))
	if imp.Status != models.ImportCompleted || imp.TotalRows != int64(rows) ||
		imp.FailedRows != 2 || imp.ImportedRows != int64(rows-2) {
		t.Fatalf("import outcome = %+v, want %d imported, 2 failed of %d (errors %+v)",
			imp, rows-2, rows, imp.Errors.V)
	}
	if len(imp.Errors.V) != 2 || imp.Errors.V[0].SKU != "FIRSTBAD" || imp.Errors.V[1].SKU != "BOUNDARY" {
		t.Fatalf("row errors = %+v, want FIRSTBAD then BOUNDARY", imp.Errors.V)
	}

	ctx := client.Context()
	cents := priceCents(t, client, workspace, list.ID)
	assertTierPrice := func(sku, label string, want int64) {
		t.Helper()
		product, err := model.Query[models.Product]().WhereEq("sku", sku).Sole(ctx)
		if err != nil {
			t.Fatalf("product %s: %v", sku, err)
		}
		tier, err := model.Query[models.PackagingTier]().
			WhereEq("product_id", product.ID).WhereEq("label", label).Sole(ctx)
		if err != nil {
			t.Fatalf("tier %s/%s: %v", sku, label, err)
		}
		got, ok := cents[tier.ID]
		if !ok {
			t.Fatalf("price %s/%s missing, want %d", sku, label, want)
		}
		if got != want {
			t.Fatalf("price %s/%s = %d, want %d", sku, label, got, want)
		}
	}
	assertTierPrice("FIRSTBAD", "Unidad", 700)
	assertTierPrice("SKU-DUP", "Unidad", 300)
	assertTierPrice("SKU-DUP", "Caja x12", 200)
	assertTierPrice("SKU-010", "Unidad", 1000)
	assertTierPrice("SKU-010", "Caja x12", 5500)

	catCount, err := model.Query[models.Category]().WhereEq("workspace_id", workspace.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if catCount != 2 {
		t.Fatalf("categories = %d, want 2 (bazar, menaje; !!! wrote none)", catCount)
	}
	if _, err := model.Query[models.Product]().WhereEq("sku", "BOUNDARY").Sole(ctx); err == nil {
		t.Fatal("BOUNDARY product exists, want none from the failed row")
	}
}

// The importer loses their role once the first chunk is in. Its rows stay,
// and the failed import still says how many it brought.
func TestAnImportStoppedHalfwayReportsTheRowsItKept(t *testing.T) {
	client, workspace, admin, _ := importSetup(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	if _, err := db.Exec(client.Context(), `create trigger demote_importer after insert on products
		when new.sku = 'SKU-0001' begin update workspace_members set role = 'rep'; end`); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("sku,name\n")
	for i := range 1500 {
		fmt.Fprintf(&b, "SKU-%04d,Producto %d\n", i, i)
	}

	imp := runImport(t, client, workspace, admin, list, "imports/halfway.csv", []byte(b.String()))
	if imp.Status != models.ImportFailed || imp.ImportedRows != 1000 {
		t.Fatalf("status = %s with %d imported rows, want failed with 1000", imp.Status, imp.ImportedRows)
	}
	client.AssertDatabaseCount("products", 1000)
}
