package catalogwrite_test

import (
	"fmt"
	"testing"

	"app/catalogwrite"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func buildBenchBatchRows(n int, version int) ([]string, []string, []catalogwrite.Row) {
	cats := []string{"Bazar", "Menaje", "Cocina", "Ferretería", "Limpieza", "Iluminación", "Textil", "Jardín"}
	catNames := make([]string, n)
	skus := make([]string, n)
	rows := make([]catalogwrite.Row, n)
	stock := models.InStock
	active := true
	for i := 0; i < n; i++ {
		cat := cats[i%len(cats)]
		sku := fmt.Sprintf("SKU-%06d", i)
		desc := fmt.Sprintf("Desc %d v%d", i, version)
		price := int64(1000 + i + version*100)
		catNames[i] = cat
		skus[i] = sku
		rows[i] = catalogwrite.Row{
			Category: &cat,
			Patch: catalogwrite.ProductPatch{
				SKU:         sku,
				Name:        fmt.Sprintf("Producto %d v%d", i, version),
				Description: &desc,
				StockStatus: &stock,
				Active:      &active,
			},
			Tier: catalogwrite.TierInput{
				Label:        "Unidad",
				UnitsPerPack: 1,
				MinPacks:     1,
			},
			PriceCents: &price,
		}
	}
	return catNames, skus, rows
}

func BenchmarkBatchApplyRowsReimport(b *testing.B) {
	const numRows = 2000
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	writes := catalogwrite.New(workspace.ID)
	ctx := client.Context()

	catNames, skus, initialRows := buildBenchBatchRows(numRows, 0)
	batch, err := writes.NewBatch(ctx, list.ID, catNames, skus)
	if err != nil {
		b.Fatal(err)
	}
	applied, errs, err := batch.ApplyRows(ctx, initialRows)
	if err != nil || len(errs) != 0 || applied != numRows {
		b.Fatalf("seed applied=%d errs=%d err=%v", applied, len(errs), err)
	}

	v1Cats, v1SKUs, v1Rows := buildBenchBatchRows(numRows, 1)
	v2Cats, v2SKUs, v2Rows := buildBenchBatchRows(numRows, 2)

	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		var cNames, s []string
		var r []catalogwrite.Row
		if i%2 == 0 {
			cNames, s, r = v1Cats, v1SKUs, v1Rows
		} else {
			cNames, s, r = v2Cats, v2SKUs, v2Rows
		}
		i++
		nb, err := writes.NewBatch(ctx, list.ID, cNames, s)
		if err != nil {
			b.Fatal(err)
		}
		applied, errs, err := nb.ApplyRows(ctx, r)
		if err != nil || len(errs) != 0 || applied != numRows {
			b.Fatalf("applied=%d errs=%d err=%v", applied, len(errs), err)
		}
	}
}
