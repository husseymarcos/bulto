package catalog

import (
	"fmt"
	"strings"
	"testing"
)

func TestParsePriceText(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		cents   int64
		present bool
		wantErr bool
	}{
		{"issue example plain cents", "266,80", 26680, true, false},
		{"issue example dollar prefix", "$ 266,80", 26680, true, false},
		{"latam grouped", "1.234,56", 123456, true, false},
		{"us grouped", "1,234.56", 123456, true, false},
		{"latam dollar prefix", "$ 1.234,56", 123456, true, false},
		{"us dollar prefix", "US$ 1,234.56", 123456, true, false},
		{"plain integer", "850", 85000, true, false},
		{"zero", "0,00", 0, true, false},
		{"one decimal digit latam", "12,5", 1250, true, false},
		{"one decimal digit us", "12.5", 1250, true, false},
		{"latam thousands no cents", "1.234", 123400, true, false},
		{"us thousands no cents", "1,234", 123400, true, false},
		{"multi groups latam", "1.234.567,89", 123456789, true, false},
		{"multi groups us", "1,234,567.89", 123456789, true, false},
		{"us dollar prefix no space", "US$12.50", 1250, true, false},
		{"lowercase us dollar prefix", "us$ 0,99", 99, true, false},
		{"dollar thousands no cents", "$1.234", 123400, true, false},
		{"repeated separator thousands", "1.234.567", 123456700, true, false},
		{"repeated separator bad last group", "1.234.56", 0, false, true},
		{"lone comma three digits short int is thousands", "12,345", 1234500, true, false},
		{"grouped tail three digits is too many decimals", "1.234,567", 0, false, true},
		{"us bad grouping after first group", "1,23.45", 0, false, true},
		{"latam bad grouping after first group", "12.34,56", 0, false, true},
		{"leading comma", ",50", 0, false, true},
		{"trailing comma", "12,", 0, false, true},
		{"one decimal digit zero", "0,5", 50, true, false},
		{"grouped billions", "999.999.999,99", 99999999999, true, false},
		{"max int64 cents", "92233720368547758,07", 9223372036854775807, true, false},
		{"one cent over max int64", "92233720368547758,08", 0, false, true},
		{"leading zeros", "000850", 85000, true, false},
		{"many leading zeros", "00000000000000000000850", 85000, true, false},
		{"negative after dollar prefix", "$ -3,50", 0, false, true},
		{"long s in prefix", "uſ$ 12,50", 0, false, true},
		{"long s prefix only", "uſ$", 0, false, true},
		{"empty", "  ", 0, false, false},
		{"negative", "-3,50", 0, false, true},
		{"three decimals latam long int", "1234,567", 0, false, true},
		{"letters", "abc", 0, false, true},
		{"bad grouping", "1.23,45", 0, false, true},
		{"overflow", "99999999999999999999,99", 0, false, true},
		{"prefix only", "$", 0, false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cents, present, err := ParsePriceText(test.text)
			if test.wantErr {
				if err == nil {
					t.Fatalf("ParsePriceText(%q) = %d, want error", test.text, cents)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePriceText(%q) error: %v", test.text, err)
			}
			if present != test.present || cents != test.cents {
				t.Fatalf("ParsePriceText(%q) = %d, %v; want %d, %v", test.text, cents, present, test.cents, test.present)
			}
		})
	}
}

func TestParsePriceTextErrorMessages(t *testing.T) {
	tests := []struct {
		text    string
		wantErr string
	}{
		{"-3,50", `price "-3,50" must not be negative`},
		{"$", `price "$" has no amount`},
		{"US$", `price "US$" has no amount`},
		{"abc", `price "abc": not a number`},
		{",50", `price ",50": not a number`},
		{"1.23,45", `price "1.23,45": invalid grouping`},
		{"1.234.56", `price "1.234.56": invalid grouping`},
		{"1234,567", `price "1234,567": more than two decimal digits`},
		{"92233720368547758,08", `price "92233720368547758,08" is out of range`},
	}
	for _, test := range tests {
		_, _, err := ParsePriceText(test.text)
		if err == nil || err.Error() != test.wantErr {
			t.Fatalf("ParsePriceText(%q) error = %v, want %q", test.text, err, test.wantErr)
		}
	}
}

// parseTextRows is ParseImportRows over typed text cells.
func parseTextRows(rows [][]string) ([]ImportRow, []RowError, error) {
	all := make([][]Cell, len(rows))
	for i, row := range rows {
		all[i] = textCells(nil, row)
	}
	return ParseImportRows(all)
}

func TestNumberCellPrices(t *testing.T) {
	tests := []struct {
		text string
		want int64
	}{
		{"19.99", 1999}, {"12.125", 1213}, {"12.124", 1212}, {"850", 85000},
		{"0.1", 10}, {"0.005", 1}, {"9.999", 1000}, {"1234567.5", 123456750},
	}
	for _, test := range tests {
		got, err := parseNumberPrice(test.text)
		if err != nil || got != test.want {
			t.Errorf("parseNumberPrice(%q) = %d, %v, want %d", test.text, got, err, test.want)
		}
	}
	for _, text := range []string{"-3.5", "92233720368547758.08", "99999999999999999999"} {
		if _, err := parseNumberPrice(text); err == nil {
			t.Errorf("parseNumberPrice(%q) succeeded, want an error", text)
		}
	}
}

func TestParseImportRows(t *testing.T) {
	rows, errs, err := parseTextRows([][]string{
		{"SKU", "Nombre", "Categoría", "Precio", "tier_label", "units_per_pack"},
		{"TAZA-12", "Taza", "Bazar", "1.234,56", "Unidad", "1"},
		{"", "Sin sku", "Bazar", "10,00", "Unidad", "1"},
		{"PLATO-1", "Plato", "Bazar", "no-es-precio", "Unidad", "1"},
		{},
		{"VASO-1", "Vaso", "", "2,50", "Caja x12", "12"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (%+v)", len(rows), rows)
	}
	if rows[0].SKU != "TAZA-12" || rows[0].PriceCents == nil || *rows[0].PriceCents != 123456 {
		t.Fatalf("first row = %+v", rows[0])
	}
	if rows[1].UnitsPerPack != 12 || rows[1].MinPacks != 1 {
		t.Fatalf("second row packs = %+v", rows[1])
	}
	if len(errs) != 2 || errs[0].Row != 3 || errs[1].Row != 4 {
		t.Fatalf("errors = %+v, want rows 3 and 4", errs)
	}
}

func TestParseImportRowsMissingHeaderColumn(t *testing.T) {
	_, _, err := parseTextRows([][]string{{"name"}, {"Taza"}})
	if err == nil {
		t.Fatal("want fatal error for missing sku column")
	}
}

func TestReadCSVRowsSemicolonDelimiter(t *testing.T) {
	rows, err := ReadCSVRows(strings.NewReader("sku;name;precio\nA-1;Taza;1.234,56\n"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, errs, err := parseTextRows(rows)
	if err != nil || len(errs) != 0 || len(parsed) != 1 {
		t.Fatalf("parsed=%+v errs=%+v err=%v", parsed, errs, err)
	}
	if parsed[0].PriceCents == nil || *parsed[0].PriceCents != 123456 {
		t.Fatalf("price = %v, want 123456", parsed[0].PriceCents)
	}
}

func TestParseImportRowsCaseAndShortRows(t *testing.T) {
	rows, errs, err := parseTextRows([][]string{
		{"sku", "name", "stock_status", "active", "price", "price"},
		{"A-1", "Taza", "IN_STOCK", "SÍ", "2,50", "9,99"},
		{"B-2", "Plato"},
		{"C-3", "Vaso", "RARO", "true", "1,00", ""},
		{"D-4", "Jarrita", "", "quizá", "1,00", ""},
		{"  ", "SinSku", "", "", "", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2 valid rows", rows)
	}
	if rows[0].StockStatus == nil || *rows[0].StockStatus != "in_stock" {
		t.Fatalf("stock_status = %v, want in_stock", rows[0].StockStatus)
	}
	if rows[0].Active == nil || !*rows[0].Active {
		t.Fatalf("active = %v, want true", rows[0].Active)
	}
	if rows[0].PriceCents == nil || *rows[0].PriceCents != 250 {
		t.Fatalf("price = %v, want 250 from the first price column", rows[0].PriceCents)
	}
	if rows[1].UnitsPerPack != 1 || rows[1].MinPacks != 1 || rows[1].PriceCents != nil {
		t.Fatalf("short row defaults = %+v", rows[1])
	}
	if len(errs) != 3 || errs[0].Row != 4 || errs[1].Row != 5 || errs[2].Row != 6 {
		t.Fatalf("errors = %+v, want rows 4, 5 and 6", errs)
	}
	if errs[0].Message != `stock_status "raro" must be in_stock, low_stock or out_of_stock` {
		t.Fatalf("stock error = %q", errs[0].Message)
	}
	if errs[1].Message != `active "quizá" must be true or false` {
		t.Fatalf("active error = %q", errs[1].Message)
	}
	if errs[2].Message != "sku is required" {
		t.Fatalf("sku error = %q", errs[2].Message)
	}
}

func TestReadCSVRowsEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want [][]string
	}{
		{"crlf semicolon", "sku;name\r\nA-1;Taza\r\n", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"no trailing newline", "sku;name\nA-1;Taza", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"trailing CR at EOF dropped", "sku;name\nA-1;Taza\r", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"blank lines skipped", "sku;name\n\nA-1;Taza\n\n", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"whitespace line is a record", "a;b\n   \nc;d\n", [][]string{{"a", "b"}, {""}, {"c", "d"}}},
		{"leading spaces trimmed", "sku; name\n A-1;  Taza\n", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"nbsp leading trimmed", "\u00a0sku;name\n\u00a0A-1;Taza\n", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"bom stripped", "\ufeffsku;name\nA-1;Taza\n", [][]string{{"sku", "name"}, {"A-1", "Taza"}}},
		{"quoted semicolon field", "sku;name\n\"A;1\";Taza\n", [][]string{{"sku", "name"}, {"A;1", "Taza"}}},
		{"quoted doubled quotes", "sku,name\nA-1,\"Ta\"\"za\"\n", [][]string{{"sku", "name"}, {"A-1", `Ta"za`}}},
		{"quoted comma price", "sku,name,precio\nA-1,Taza,\"1,234.56\"\n", [][]string{{"sku", "name", "precio"}, {"A-1", "Taza", "1,234.56"}}},
		{"bare CR inside field kept", "a;b\nx\ry;z\n", [][]string{{"a", "b"}, {"x\ry", "z"}}},
		{"empty trailing fields", "a;b;\n1;;\n", [][]string{{"a", "b", ""}, {"1", "", ""}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows, err := ReadCSVRows(strings.NewReader(test.in))
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != len(test.want) {
				t.Fatalf("rows = %q, want %q", rows, test.want)
			}
			for i := range rows {
				if len(rows[i]) != len(test.want[i]) {
					t.Fatalf("rows = %q, want %q", rows, test.want)
				}
				for j := range rows[i] {
					if rows[i][j] != test.want[i][j] {
						t.Fatalf("rows = %q, want %q", rows, test.want)
					}
				}
			}
		})
	}
}

func TestReadCSVRowsEmptyAndBareQuote(t *testing.T) {
	for _, in := range []string{"", "\n\n", "\r\n"} {
		if _, err := ReadCSVRows(strings.NewReader(in)); err == nil || err.Error() != "the file is empty" {
			t.Fatalf("ReadCSVRows(%q) error = %v, want the file is empty", in, err)
		}
	}
	if _, err := ReadCSVRows(strings.NewReader("sku;name\nA\"-1;Taza\n")); err == nil {
		t.Fatal("want error for bare quote")
	}
}

// parseViaPipeline is the pre-fusion job pipeline ParseImportCSV must match.
func parseViaPipeline(t *testing.T, in string) ([]ImportRow, []RowError, error) {
	t.Helper()
	raw, err := ReadCSVRows(strings.NewReader(in))
	if err != nil {
		return nil, nil, err
	}
	return parseTextRows(raw)
}

func equalStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalInt64Ptr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func assertSameImport(t *testing.T, in string) {
	t.Helper()
	gotRows, gotErrs, gotErr := ParseImportCSV([]byte(in))
	wantRows, wantErrs, wantErr := parseViaPipeline(t, in)
	if (gotErr == nil) != (wantErr == nil) {
		t.Fatalf("ParseImportCSV(%q) err = %v, pipeline err = %v", in, gotErr, wantErr)
	}
	if gotErr != nil && gotErr.Error() != wantErr.Error() {
		t.Fatalf("ParseImportCSV(%q) err = %q, pipeline err = %q", in, gotErr, wantErr)
	}
	if len(gotRows) != len(wantRows) {
		t.Fatalf("ParseImportCSV(%q) rows = %+v, pipeline rows = %+v", in, gotRows, wantRows)
	}
	for i := range wantRows {
		g, w := gotRows[i], wantRows[i]
		if g.Row != w.Row || g.SKU != w.SKU || g.Name != w.Name || g.TierLabel != w.TierLabel ||
			g.UnitsPerPack != w.UnitsPerPack || g.MinPacks != w.MinPacks ||
			!equalStrPtr(g.Description, w.Description) || !equalStrPtr(g.Category, w.Category) ||
			!equalStrPtr(g.StockStatus, w.StockStatus) || !equalBoolPtr(g.Active, w.Active) ||
			!equalInt64Ptr(g.PriceCents, w.PriceCents) {
			t.Fatalf("ParseImportCSV(%q) row %d = %+v, pipeline = %+v", in, i, g, w)
		}
	}
	if len(gotErrs) != len(wantErrs) {
		t.Fatalf("ParseImportCSV(%q) errs = %+v, pipeline errs = %+v", in, gotErrs, wantErrs)
	}
	for i := range wantErrs {
		if gotErrs[i] != wantErrs[i] {
			t.Fatalf("ParseImportCSV(%q) err %d = %+v, pipeline = %+v", in, i, gotErrs[i], wantErrs[i])
		}
	}
}

func TestParseImportCSVMatchesPipeline(t *testing.T) {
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

func TestParseImportCSVParallelMatchesPipeline(t *testing.T) {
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

func TestParseImportCSVParallelQuotedMatchesPipeline(t *testing.T) {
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
