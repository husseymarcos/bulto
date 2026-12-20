package jobs

import (
	"fmt"
	"testing"

	"github.com/xuri/excelize/v2"
)

func buildBenchXLSX(tb testing.TB, numRows int) []byte {
	tb.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		tb.Fatal(err)
	}
	header := []any{"sku", "name", "description", "category", "stock_status", "active", "tier_label", "units_per_pack", "min_packs", "price"}
	if err := sw.SetRow("A1", header); err != nil {
		tb.Fatal(err)
	}
	cats := []string{"Bazar", "Menaje", "Cocina", "Ferretería", "Limpieza", "Iluminación", "Textil", "Jardín"}
	row := make([]any, 10)
	for i := 0; i < numRows; i++ {
		row[0] = fmt.Sprintf("SKU-%06d", i)
		row[1] = fmt.Sprintf("Producto %d", i)
		row[2] = fmt.Sprintf("Descripción del producto %d", i)
		row[3] = cats[i%len(cats)]
		row[4] = "in_stock"
		row[5] = "true"
		row[6] = "Unidad"
		row[7] = 1
		row[8] = 1
		row[9] = fmt.Sprintf("1.%03d,%02d", (i%900)+100, i%100)
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := sw.SetRow(cell, row); err != nil {
			tb.Fatal(err)
		}
	}
	if err := sw.Flush(); err != nil {
		tb.Fatal(err)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkParseStoredImportXLSX(b *testing.B) {
	const numRows = 10_000
	data := buildBenchXLSX(b, numRows)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, errs, err := parseStoredImport(data, "imports/catalogo.xlsx")
		if err != nil || len(errs) != 0 || len(rows) != numRows {
			b.Fatalf("rows=%d errs=%d err=%v", len(rows), len(errs), err)
		}
	}
}
