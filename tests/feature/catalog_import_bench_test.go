package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/catalogimport"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func buildJobBenchCSV(n int, version int) []byte {
	var b strings.Builder
	b.Grow(n * 96)
	b.WriteString("sku,name,description,category,stock_status,active,tier_label,units_per_pack,min_packs,price\n")
	cats := []string{"Bazar", "Menaje", "Cocina", "Ferretería", "Limpieza", "Iluminación", "Textil", "Jardín"}
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "SKU-%06d,Producto %d v%d,Desc %d v%d,%s,in_stock,true,Unidad,1,1,\"1,%03d.%02d\"\n",
			i, i, version, i, version, cats[i%len(cats)], (i%800)+100+version, i%100)
	}
	return []byte(b.String())
}

func BenchmarkImportCatalogJobReimport(b *testing.B) {
	const numRows = 2000
	client := tests.New(b, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	ctx := client.Context()

	seedPath := "imports/seed.csv"
	if err := storage.Put(ctx, seedPath, buildJobBenchCSV(numRows, 0)); err != nil {
		b.Fatal(err)
	}
	seedImp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "seed.csv", StoragePath: seedPath, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &seedImp); err != nil {
		b.Fatal(err)
	}
	if err := (catalogimport.ImportCatalog{ImportID: seedImp.ID}).Handle(ctx); err != nil {
		b.Fatal(err)
	}

	v1Path := "imports/v1.csv"
	v2Path := "imports/v2.csv"
	if err := storage.Put(ctx, v1Path, buildJobBenchCSV(numRows, 1)); err != nil {
		b.Fatal(err)
	}
	if err := storage.Put(ctx, v2Path, buildJobBenchCSV(numRows, 2)); err != nil {
		b.Fatal(err)
	}
	imp1 := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "v1.csv", StoragePath: v1Path, Status: models.ImportQueued,
	}
	imp2 := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "v2.csv", StoragePath: v2Path, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp1); err != nil {
		b.Fatal(err)
	}
	if err := model.Create(ctx, &imp2); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		id := imp1.ID
		if i%2 == 1 {
			id = imp2.ID
		}
		i++
		if err := (catalogimport.ImportCatalog{ImportID: id}).Handle(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
