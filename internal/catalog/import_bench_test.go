package catalog

import (
	"fmt"
	"strings"
	"testing"
)

func buildBenchCSV(rows int, quoteEvery int) []byte {
	var b strings.Builder
	b.Grow(rows * 96)
	b.WriteString("sku,name,description,category,stock_status,active,tier_label,units_per_pack,min_packs,price\n")
	cats := []string{"Bazar", "Menaje", "Cocina", "Ferretería", "Limpieza", "Iluminación", "Textil", "Jardín"}
	for i := 0; i < rows; i++ {
		cat := cats[i%len(cats)]
		if quoteEvery > 0 && i%quoteEvery == 0 {
			if i%5 == 0 {
				fmt.Fprintf(&b, "SKU-%06d,\"Producto \"\"Especial\"\" %d, ed. %d\",\"Desc, con coma %d\",%s,in_stock,true,Unidad,1,1,\"1,%03d.%02d\"\n",
					i, i, i%10, i, cat, (i%900)+100, i%100)
			} else {
				fmt.Fprintf(&b, "SKU-%06d,Producto %d,Desc %d,%s,in_stock,true,Unidad,1,1,\"1,%03d.%02d\"\n",
					i, i, i, cat, (i%900)+100, i%100)
			}
		} else {
			fmt.Fprintf(&b, "SKU-%06d,Producto %d,Desc %d,%s,in_stock,true,Unidad,1,1,%d.%02d\n",
				i, i, i, cat, (i%900)+100, i%100)
		}
	}
	return []byte(b.String())
}

func BenchmarkParseImportCSVQuotedAll(b *testing.B) {
	data := buildBenchCSV(50_000, 1)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, errs, err := ParseImportCSV(data)
		if err != nil || len(errs) != 0 || len(rows) != 50_000 {
			b.Fatalf("rows=%d errs=%d err=%v", len(rows), len(errs), err)
		}
	}
}

func BenchmarkParseImportCSVQuotedSparse(b *testing.B) {
	data := buildBenchCSV(50_000, 100)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, errs, err := ParseImportCSV(data)
		if err != nil || len(errs) != 0 || len(rows) != 50_000 {
			b.Fatalf("rows=%d errs=%d err=%v", len(rows), len(errs), err)
		}
	}
}

func BenchmarkParseImportCSVUnquoted(b *testing.B) {
	data := buildBenchCSV(50_000, 0)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rows, errs, err := ParseImportCSV(data)
		if err != nil || len(errs) != 0 || len(rows) != 50_000 {
			b.Fatalf("rows=%d errs=%d err=%v", len(rows), len(errs), err)
		}
	}
}
