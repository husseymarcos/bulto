package catalog

import (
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

func TestParseImportRows(t *testing.T) {
	rows, errs, err := ParseImportRows([][]string{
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
	_, _, err := ParseImportRows([][]string{{"name"}, {"Taza"}})
	if err == nil {
		t.Fatal("want fatal error for missing sku column")
	}
}

func TestReadCSVRowsSemicolonDelimiter(t *testing.T) {
	rows, err := ReadCSVRows(strings.NewReader("sku;name;precio\nA-1;Taza;1.234,56\n"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, errs, err := ParseImportRows(rows)
	if err != nil || len(errs) != 0 || len(parsed) != 1 {
		t.Fatalf("parsed=%+v errs=%+v err=%v", parsed, errs, err)
	}
	if parsed[0].PriceCents == nil || *parsed[0].PriceCents != 123456 {
		t.Fatalf("price = %v, want 123456", parsed[0].PriceCents)
	}
}
