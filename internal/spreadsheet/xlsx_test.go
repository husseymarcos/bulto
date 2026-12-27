package spreadsheet

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"app/internal/xlsxtest"
)

// xlsxWithPriceCell builds a one-product workbook whose price cell is raw
// worksheet XML, because test workbooks write shorter numbers than Excel does.
func xlsxWithPriceCell(t *testing.T, cell string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	text := func(ref, value string) string {
		return `<c r="` + ref + `" t="inlineStr"><is><t>` + value + `</t></is></c>`
	}
	for name, content := range map[string]string{
		"xl/workbook.xml": `<workbook><sheets><sheet name="Lista" sheetId="1"/></sheets></workbook>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1">` +
			text("A1", "sku") + text("B1", "nombre") + text("C1", "precio") +
			`</row><row r="2">` + text("A2", "T-1") + text("B2", "Taza") + cell + `</row></sheetData></worksheet>`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSXPricesAsExcelStoresThem(t *testing.T) {
	tests := []struct {
		name, cell string
		want       int64
	}{
		{"binary noise", `<c r="C2"><v>19.989999999999998</v></c>`, 1999},
		{"computed fraction", `<c r="C2"><f>48.5/4*1</f><v>12.125</v></c>`, 1213},
		{"explicit number type", `<c r="C2" t="n"><v>1234.5</v></c>`, 123450},
		{"exponent", `<c r="C2"><v>1.25E3</v></c>`, 125000},
		{"typed text keeps thousands", `<c r="C2" t="inlineStr"><is><t>12.125</t></is></c>`, 1212500},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows, errs, err := Read("lista.xlsx", xlsxWithPriceCell(t, test.cell))
			if err != nil || len(errs) != 0 || len(rows) != 1 || rows[0].PriceCents == nil {
				t.Fatalf("rows=%+v errs=%+v err=%v", rows, errs, err)
			}
			if *rows[0].PriceCents != test.want {
				t.Fatalf("price = %d, want %d", *rows[0].PriceCents, test.want)
			}
		})
	}
}

func TestParseXLSXStream(t *testing.T) {
	// 1. Standard file with shared strings, numbers, booleans, XML entities,
	// blank rows, sparse columns, invalid rows, and multiple sheets.
	wb := xlsxtest.New()
	wb.SharedStrings = true
	wb.NewSheet("SecondSheet")
	wb.SetCell("SecondSheet", "A1", "ignored")

	// Blank row 1, header on row 2.
	for col, header := range []string{"SKU", "Nombre", "Descripción", "Categoría", "stock_status", "activo", "tier_label", "units_per_pack", "min_packs", "Precio"} {
		wb.SetCell("Sheet1", xlsxtest.CellName(col+1, 2), header)
	}

	// Row 3: normal row with XML entities & accents & boolean.
	wb.SetCell("Sheet1", "A3", "LED-9W")
	wb.SetCell("Sheet1", "B3", `Lámpara & "Tubo" <LED>`)
	wb.SetCell("Sheet1", "C3", "Luz cálida's")
	wb.SetCell("Sheet1", "D3", "Iluminación")
	wb.SetCell("Sheet1", "E3", "in_stock")
	wb.SetCell("Sheet1", "F3", true)
	wb.SetCell("Sheet1", "G3", "Caja x12")
	wb.SetCell("Sheet1", "H3", 12)
	wb.SetCell("Sheet1", "I3", 2)
	wb.SetCell("Sheet1", "J3", "1.234,56")

	// Row 4: blank (skipped).
	// Row 5: sparse row (only A, B, J set) with numeric price.
	wb.SetCell("Sheet1", "A5", "TAZA-1")
	wb.SetCell("Sheet1", "B5", "Taza")
	wb.SetCell("Sheet1", "J5", 850.5)

	// Row 6: invalid row (bad price) to verify row numbering matches.
	wb.SetCell("Sheet1", "A6", "BAD-1")
	wb.SetCell("Sheet1", "B6", "Malo")
	wb.SetCell("Sheet1", "J6", "no-es-precio")

	// Row 7: boolean false.
	wb.SetCell("Sheet1", "A7", "OFF-1")
	wb.SetCell("Sheet1", "B7", "Inactivo")
	wb.SetCell("Sheet1", "F7", false)

	rows, errs, err := Read("test.xlsx", wb.Bytes())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}
	if len(errs) != 1 {
		t.Fatalf("errs = %d, want 1: %+v", len(errs), errs)
	}

	first := rows[0]
	if first.Row != 3 || first.SKU != "LED-9W" || first.Name != `Lámpara & "Tubo" <LED>` ||
		first.Description == nil || *first.Description != "Luz cálida's" ||
		first.Category == nil || *first.Category != "Iluminación" ||
		first.StockStatus == nil || *first.StockStatus != "in_stock" ||
		first.Active == nil || !*first.Active || first.TierLabel != "Caja x12" ||
		first.UnitsPerPack != 12 || first.MinPacks != 2 ||
		first.PriceCents == nil || *first.PriceCents != 123456 {
		t.Fatalf("row 3 = %+v", first)
	}
	second := rows[1]
	if second.Row != 5 || second.SKU != "TAZA-1" || second.Name != "Taza" ||
		second.Description != nil || second.Category != nil || second.StockStatus != nil || second.Active != nil ||
		second.TierLabel != "Unidad" || second.UnitsPerPack != 1 || second.MinPacks != 1 ||
		second.PriceCents == nil || *second.PriceCents != 85050 {
		t.Fatalf("row 5 = %+v", second)
	}
	third := rows[2]
	if third.Row != 7 || third.SKU != "OFF-1" || third.Name != "Inactivo" ||
		third.Active == nil || *third.Active || third.PriceCents != nil {
		t.Fatalf("row 7 = %+v", third)
	}
	wantErr := RowError{Row: 6, SKU: "BAD-1", Message: `el precio "no-es-precio" no es válido. Usá, por ejemplo, 1.234,56.`}
	if errs[0] != wantErr {
		t.Fatalf("row err = %+v, want %+v", errs[0], wantErr)
	}

	// 2. Inline-string file (what the stream fixture uses).
	streamData := buildBenchXLSX(t, 200)
	gotRows, gotErrs, gotErr := Read("stream.xlsx", streamData)
	if gotErr != nil || len(gotErrs) != 0 || len(gotRows) != 200 {
		t.Fatalf("stream rows=%d errs=%+v err=%v", len(gotRows), gotErrs, gotErr)
	}
	for i, row := range gotRows {
		if row.Row != int64(i+2) || row.SKU != fmt.Sprintf("SKU-%06d", i) || row.Name != "Producto "+strconv.Itoa(i) ||
			row.TierLabel != "Unidad" || row.UnitsPerPack != 1 || row.MinPacks != 1 ||
			row.PriceCents == nil || *row.PriceCents != int64((i%900)+1100)*100+int64(i%100) {
			t.Fatalf("stream row %d = %+v", i, row)
		}
	}

	// 3. Invalid zip bytes return "could not open the Excel file".
	if _, _, err := Read("bad.xlsx", []byte("not a zip")); err == nil {
		t.Fatal("want error for invalid xlsx")
	}

	// 4. Empty sheet returns "El archivo está vacío.".
	empty := xlsxtest.New()
	if _, _, err := Read("empty.xlsx", empty.Bytes()); err == nil || err.Error() != "El archivo está vacío." {
		t.Fatalf("empty xlsx err = %v, want 'El archivo está vacío.'", err)
	}
}

func buildRawXLSX(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSXSkipUntilBoundariesAndComments(t *testing.T) {
	t.Run("closing delimiter split across ErrBufferFull boundary", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body string
			end  string
		}{
			{"comment split before >", strings.Repeat("x", xmlBufSize-2) + "--", "-->"},
			{"comment split before ->", strings.Repeat("x", xmlBufSize-1) + "-", "-->"},
			{"cdata split before >", strings.Repeat("x", xmlBufSize-2) + "]]", "]]>"},
			{"pi split before >", strings.Repeat("x", xmlBufSize-1) + "?", "?>"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stream := tc.body + tc.end[len(tc.end)-1:] + "AFTER"
				if tc.name == "comment split before ->" {
					stream = tc.body + "->" + "AFTER"
				}
				br := bufio.NewReaderSize(strings.NewReader(stream), xmlBufSize)
				if err := skipUntil(br, nil, tc.end); err != nil {
					t.Fatalf("skipUntil err = %v", err)
				}
				rest, err := br.ReadString('\n')
				if err != nil && rest != "AFTER" {
					t.Fatalf("rest = %q, err = %v, want AFTER", rest, err)
				}
				if rest != "AFTER" {
					t.Fatalf("rest = %q, want AFTER", rest)
				}
			})
		}
	})

	t.Run("comment opening <!--> does not false-match -->", func(t *testing.T) {
		sheet := `<worksheet><sheetData>` +
			`<!--> <row r="99"><c r="A99" t="inlineStr"><is><t>HIDDEN</t></is></c></row> -->` +
			`<row r="1"><c r="A1" t="inlineStr"><is><t>sku</t></is></c><c r="B1" t="inlineStr"><is><t>nombre</t></is></c></row>` +
			`<row r="2"><c r="A2" t="inlineStr"><is><t>SKU-1</t></is></c><c r="B2" t="inlineStr"><is><t>Taza</t></is></c></row>` +
			`</sheetData></worksheet>`
		data := buildRawXLSX(t, map[string]string{
			"xl/workbook.xml":          `<workbook><sheets><sheet name="Lista" sheetId="1"/></sheets></workbook>`,
			"xl/worksheets/sheet1.xml": sheet,
		})
		rows, errs, err := Read("comment.xlsx", data)
		if err != nil || len(errs) != 0 || len(rows) != 1 || rows[0].SKU != "SKU-1" {
			t.Fatalf("rows=%+v errs=%+v err=%v", rows, errs, err)
		}
	})
}

func TestXLSXXMLEntityAcrossChunkBoundary(t *testing.T) {
	// Place "&amp;" so it straddles the 64 KiB bufio.Reader chunk boundary in
	// both inline strings and shared strings.
	prefix := strings.Repeat("a", xmlBufSize-3)
	rawName := prefix + "&amp;fin"
	wantName := prefix + "&fin"

	t.Run("inlineStr", func(t *testing.T) {
		sheet := `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="inlineStr"><is><t>sku</t></is></c><c r="B1" t="inlineStr"><is><t>nombre</t></is></c></row>` +
			`<row r="2"><c r="A2" t="inlineStr"><is><t>S-1</t></is></c><c r="B2" t="inlineStr"><is><t>` + rawName + `</t></is></c></row>` +
			`</sheetData></worksheet>`
		data := buildRawXLSX(t, map[string]string{
			"xl/workbook.xml":          `<workbook><sheets><sheet name="Lista" sheetId="1"/></sheets></workbook>`,
			"xl/worksheets/sheet1.xml": sheet,
		})
		rows, errs, err := Read("inline.xlsx", data)
		if err != nil || len(errs) != 0 || len(rows) != 1 {
			t.Fatalf("rows=%d errs=%+v err=%v", len(rows), errs, err)
		}
		if rows[0].Name != wantName {
			t.Fatalf("name tail = %q, want %q", rows[0].Name[len(rows[0].Name)-10:], wantName[len(wantName)-10:])
		}
	})

	t.Run("sharedStrings", func(t *testing.T) {
		sst := `<sst count="4" uniqueCount="4"><si><t>sku</t></si><si><t>nombre</t></si><si><t>S-1</t></si><si><t>` + rawName + `</t></si></sst>`
		sheet := `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
			`<row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2" t="s"><v>3</v></c></row>` +
			`</sheetData></worksheet>`
		data := buildRawXLSX(t, map[string]string{
			"xl/workbook.xml":          `<workbook><sheets><sheet name="Lista" sheetId="1"/></sheets></workbook>`,
			"xl/sharedStrings.xml":     sst,
			"xl/worksheets/sheet1.xml": sheet,
		})
		rows, errs, err := Read("shared.xlsx", data)
		if err != nil || len(errs) != 0 || len(rows) != 1 {
			t.Fatalf("rows=%d errs=%+v err=%v", len(rows), errs, err)
		}
		if rows[0].Name != wantName {
			t.Fatalf("name tail = %q, want %q", rows[0].Name[len(rows[0].Name)-10:], wantName[len(wantName)-10:])
		}
	})
}

func TestXLSXSheetlessWorkbookReturnsError(t *testing.T) {
	data := buildRawXLSX(t, map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`</Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>` +
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets/></workbook>`,
	})
	if _, _, err := Read("nosheets.xlsx", data); err == nil {
		t.Fatal("Read(sheetless) = nil, want error")
	}
}
