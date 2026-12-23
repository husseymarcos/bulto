package spreadsheet

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func assertSameImport(t *testing.T, in string) {
	t.Helper()
	wantRows, wantErrs, wantErr := referenceImportCSV([]byte(in))
	if diff := checkCSVImport([]byte(in), wantRows, wantErrs, wantErr); diff != "" {
		t.Fatalf("input %q: %s", in, diff)
	}
}

func TestReadReportsBadRowsAndKeepsTheRest(t *testing.T) {
	rows, errs, err := Read("lista.csv", []byte("sku;name;stock_status;active;unidades;price;price\n"+
		"A-1; Taza ;IN_STOCK;SÍ;12;2,50;9,99\n"+
		"B-2;Plato\n"+
		"\n"+
		"C-3;Vaso;RARO\n"+
		"D-4;Jarra;;quizá\n"+
		"  ;Sin sku\n"+
		"E-5\n"+
		"F-6;Olla;;;1,5\n"+
		"G-7;Pava;;;;gratis\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2 valid rows", rows)
	}
	first := rows[0]
	if first.Row != 2 || first.Name != "Taza" || *first.StockStatus != "in_stock" || !*first.Active ||
		first.UnitsPerPack != 12 || *first.PriceCents != 250 || first.TierLabel != "Unidad" {
		t.Fatalf("first row = %s, want the first price column and normalized values", describeRow(first))
	}
	if second := rows[1]; second.UnitsPerPack != 1 || second.MinPacks != 1 || second.PriceCents != nil || second.Active != nil {
		t.Fatalf("short row = %s, want defaults", describeRow(second))
	}
	want := []RowError{
		{5, "C-3", `el stock "RARO" no es válido. Usá in_stock, low_stock u out_of_stock.`},
		{6, "D-4", `"activo" dice "quizá". Usá sí o no.`},
		{7, "", "falta el SKU."},
		{8, "E-5", "falta el nombre."},
		{9, "F-6", `"1,5" no es una cantidad válida. Usá un número entero desde 1.`},
		{10, "G-7", `el precio "gratis" no es válido. Usá, por ejemplo, 1.234,56.`},
	}
	if fmt.Sprint(errs) != fmt.Sprint(want) {
		t.Fatalf("errors:\n%v\nwant:\n%v", errs, want)
	}
}

func TestReadTakesAClosedPackPrice(t *testing.T) {
	rows, errs, err := Read("lista.csv", []byte("sku;nombre;presentacion;unidades;precio;precio_pack\n"+
		"A-1;Foco;Pack x60;60;gratis;1.000,00\n"+
		"A-1;Foco;Unidad;1;20,00;\n"+
		"B-2;Cable;Pack x10;10;;gratis\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].PackPriceCents == nil || *rows[0].PackPriceCents != 100000 || rows[0].PriceCents != nil {
		t.Fatalf("rows = %+v, want the pack at 100000 cents and the unit column ignored", rows)
	}
	if rows[1].PackPriceCents != nil || rows[1].PriceCents == nil || *rows[1].PriceCents != 2000 {
		t.Fatalf("unit row = %s, want only a unit price", describeRow(rows[1]))
	}
	if len(errs) != 1 || errs[0].Row != 4 {
		t.Fatalf("errors = %+v, want row 4 rejected", errs)
	}
}

func TestReadExplainsUnreadableFiles(t *testing.T) {
	tests := []struct{ name, file, in, want string }{
		{"empty", "a.csv", "", "El archivo está vacío."},
		{"only blanks", "a.csv", "\n  \n", "El archivo está vacío."},
		{"no sku column", "a.csv", "codigo,nombre\n", `Falta la columna "sku".`},
		{"no name column", "a.csv", "sku,precio\n", `Falta la columna "nombre".`},
		{"stray quote", "a.csv", "sku,name\nA,Ta\"za\n", "El CSV tiene comillas mal cerradas en la línea 2."},
		{"not a workbook", "a.XLSX", "not a zip", "No pudimos abrir el Excel. Guardalo de nuevo como .xlsx y probá otra vez."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := Read(test.file, []byte(test.in))
			if _, ok := errors.AsType[*FileError](err); !ok || err.Error() != test.want {
				t.Fatalf("err = %v, want FileError %q", err, test.want)
			}
		})
	}
}

// Excel shows one row number beside each of these, blank rows included.
func TestRowNumbersMatchTheFile(t *testing.T) {
	tests := []struct {
		name, in string
		want     int64
	}{
		{"blank lines", "sku,name\n\n\n,Taza\n", 4},
		{"blank lines before the header", "\n\nsku,name\n,Taza\n", 4},
		{"a cell with a line break is one row", "sku,name\nA,\"Ta\nza\"\n\n,Vaso\n", 4},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, errs, err := Read("lista.csv", []byte(test.in))
			if err != nil || len(errs) != 1 || errs[0].Row != test.want {
				t.Fatalf("errs = %+v, err = %v, want one on row %d", errs, err, test.want)
			}
		})
	}
}

func TestReadDecodesWindows1252(t *testing.T) {
	rows, _, err := Read("lista.csv", []byte("sku;nombre\nA-1;Pa\xf1o\n"))
	if err != nil || len(rows) != 1 || rows[0].Name != "Paño" {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
}

func TestCSVMatchesStdlib(t *testing.T) {
	inputs := []string{
		"",
		"\n\n",
		"   \n",
		"sku;name\n",
		"SKU;Nombre;Categoría;Precio;Stock;Activo\nTAZA-1;Taza;Bazar;1.234,56;IN_STOCK;SÍ\nVASO-2;Vaso;;2,50;;no\n",
		"sku,name,precio\nA-1,Taza,\"1,234.56\"\nB-2,\"Ta\"\"za\",10.00\n",
		"\ufeffsku;name\r\nA-1;Taza\r\n",
		"sku;name\n\n   \nA-1;Taza\n\nB-2;Plato",
		"\n\nsku;name\nA-1;Taza\nB-2;Plato\n",
		"  \nsku;name\nA-1;Taza\n",
		"sku;name;precio\nA-1;Taza;no-es-precio\n;Sin sku;1,00\nB-2;Vaso;2,50\n",
		"name;precio\nTaza;1,00\n",
		"sku;precio\nA-1;1,00\n",
		"sku;name\nA\"-1;Taza\n",
		"sku;name;\nA-1;Taza;\n",
		"sku;name\nA-1;Taza\r",
		"sku;name\n\u00a0A-1;  Taza\n",
		"sku;name;stock;active\nA-1;Taza;RARO;quizá\n",
	}
	for _, in := range inputs {
		assertSameImport(t, in)
	}
}

func TestCSVParallelMatchesStdlib(t *testing.T) {
	old := csvParallelThreshold
	csvParallelThreshold = 1
	defer func() { csvParallelThreshold = old }()

	var b strings.Builder
	b.WriteString("\nSKU;Nombre;Categoría;Stock;Activo;Precio\n")
	for i := 0; i < 5000; i++ {
		switch {
		case i%97 == 0 && i > 0:
			b.WriteString("\n")
		case i%89 == 0 && i > 0:
			b.WriteString("   \n")
		case i%101 == 0 && i > 0:
			fmt.Fprintf(&b, "ART-%d;Prod %d;Bazar;in_stock;sí;no-es-precio\n", i, i)
		case i%103 == 0 && i > 0:
			fmt.Fprintf(&b, ";Prod %d;Bazar;in_stock;sí;1,00\n", i)
		default:
			fmt.Fprintf(&b, "ART-%d;Prod %d;Bazar;low_stock;true;%d.%03d,%02d\n", i, i, 1+i%999, (i*7)%1000, i%100)
		}
	}
	assertSameImport(t, b.String())
}

func TestCSVParallelQuotedMatchesStdlib(t *testing.T) {
	old := csvParallelThreshold
	csvParallelThreshold = 1
	defer func() { csvParallelThreshold = old }()

	var b strings.Builder
	b.WriteString("\ufeffSKU,Nombre,Descripción,Categoría,Stock,Activo,Precio\r\n")
	for i := 0; i < 3000; i++ {
		switch {
		case i%113 == 0 && i > 0:
			b.WriteString("\r\n")
		case i%97 == 0 && i > 0:
			fmt.Fprintf(&b, "ART-%d,\"Prod \"\"Especial\"\", #%d\",\"Desc, con coma\",Bazar,in_stock,sí,\"1,%03d.%02d\"\r\n", i, i, (i%900)+100, i%100)
		case i%101 == 0 && i > 0:
			fmt.Fprintf(&b, "ART-%d,\"Malo\",,Bazar,in_stock,true,\"no-es-precio\"\r\n", i)
		default:
			fmt.Fprintf(&b, "ART-%d,Prod %d,Desc %d,Bazar,low_stock,true,\"%d,%03d.%02d\"\r\n", i, i, i, 1+i%9, (i*7)%1000, i%100)
		}
	}
	assertSameImport(t, b.String())

	// Multiline quoted field triggers streaming encoding/csv fallback and matches identically.
	b.WriteString("ART-MULTI,\"Nombre\ncon salto\",\"Desc \"\"doble\"\"\nlinea 2\",Bazar,in_stock,true,\"1,234.56\"\r\n")
	assertSameImport(t, b.String())
}
