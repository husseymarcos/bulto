package spreadsheet

import (
	"fmt"
	"testing"

	"app/internal/xlsxtest"
)

func buildBenchXLSX(tb testing.TB, numRows int) []byte {
	tb.Helper()
	wb := xlsxtest.New()
	header := []any{"sku", "name", "description", "category", "stock_status", "active", "tier_label", "units_per_pack", "min_packs", "price"}
	for i, value := range header {
		wb.SetCell("Sheet1", xlsxtest.CellName(i+1, 1), value)
	}
	cats := []string{"Bazar", "Menaje", "Cocina", "Ferretería", "Limpieza", "Iluminación", "Textil", "Jardín"}
	for i := 0; i < numRows; i++ {
		row := []any{
			fmt.Sprintf("SKU-%06d", i),
			fmt.Sprintf("Producto %d", i),
			fmt.Sprintf("Descripción del producto %d", i),
			cats[i%len(cats)],
			"in_stock",
			"true",
			"Unidad",
			1,
			1,
			fmt.Sprintf("1.%03d,%02d", (i%900)+100, i%100),
		}
		for col, value := range row {
			wb.SetCell("Sheet1", xlsxtest.CellName(col+1, i+2), value)
		}
	}
	return wb.Bytes()
}

func BenchmarkXLSX(b *testing.B) {
	const numRows = 10_000
	data := buildBenchXLSX(b, numRows)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, errs, err := Read("catalogo.xlsx", data)
		if err != nil || len(errs) != 0 || len(rows) != numRows {
			b.Fatalf("rows=%d errs=%d err=%v", len(rows), len(errs), err)
		}
	}
}
