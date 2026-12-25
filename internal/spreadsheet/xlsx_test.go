package spreadsheet

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func parseXLSXViaExcelize(data []byte) ([]Row, []RowError, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, errors.New("workbook has no sheets")
	}
	raw, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, nil, err
	}
	rows := newTable(0)
	for i, texts := range raw {
		var cells []cell
		for _, text := range texts {
			cells = append(cells, cell{text: text})
		}
		if err := rows.feed(int64(i+1), cells); err != nil {
			return nil, nil, err
		}
	}
	return rows.finish()
}

// xlsxWithPriceCell builds a one-product workbook whose price cell is raw
// worksheet XML, because excelize writes shorter numbers than Excel does.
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

func TestParseXLSXStreamMatchesExcelize(t *testing.T) {
	// 1. Standard file with shared strings, numbers, booleans, XML entities,
	// blank rows, sparse columns, invalid rows, and multiple sheets.
	f := excelize.NewFile()
	defer f.Close()
	_, _ = f.NewSheet("SecondSheet")
	_ = f.SetCellValue("SecondSheet", "A1", "ignored")

	// Blank row 1, header on row 2.
	_ = f.SetCellValue("Sheet1", "A2", "SKU")
	_ = f.SetCellValue("Sheet1", "B2", "Nombre")
	_ = f.SetCellValue("Sheet1", "C2", "Descripción")
	_ = f.SetCellValue("Sheet1", "D2", "Categoría")
	_ = f.SetCellValue("Sheet1", "E2", "stock_status")
	_ = f.SetCellValue("Sheet1", "F2", "activo")
	_ = f.SetCellValue("Sheet1", "G2", "tier_label")
	_ = f.SetCellValue("Sheet1", "H2", "units_per_pack")
	_ = f.SetCellValue("Sheet1", "I2", "min_packs")
	_ = f.SetCellValue("Sheet1", "J2", "Precio")

	// Row 3: normal row with XML entities & accents & boolean.
	_ = f.SetCellValue("Sheet1", "A3", "LED-9W")
	_ = f.SetCellValue("Sheet1", "B3", `Lámpara & "Tubo" <LED>`)
	_ = f.SetCellValue("Sheet1", "C3", "Luz cálida's")
	_ = f.SetCellValue("Sheet1", "D3", "Iluminación")
	_ = f.SetCellValue("Sheet1", "E3", "in_stock")
	_ = f.SetCellValue("Sheet1", "F3", true)
	_ = f.SetCellValue("Sheet1", "G3", "Caja x12")
	_ = f.SetCellValue("Sheet1", "H3", 12)
	_ = f.SetCellValue("Sheet1", "I3", 2)
	_ = f.SetCellValue("Sheet1", "J3", "1.234,56")

	// Row 4: blank (skipped).
	// Row 5: sparse row (only A, B, J set) with numeric price.
	_ = f.SetCellValue("Sheet1", "A5", "TAZA-1")
	_ = f.SetCellValue("Sheet1", "B5", "Taza")
	_ = f.SetCellValue("Sheet1", "J5", 850.5)

	// Row 6: invalid row (bad price) to verify row numbering matches.
	_ = f.SetCellValue("Sheet1", "A6", "BAD-1")
	_ = f.SetCellValue("Sheet1", "B6", "Malo")
	_ = f.SetCellValue("Sheet1", "J6", "no-es-precio")

	// Row 7: boolean false.
	_ = f.SetCellValue("Sheet1", "A7", "OFF-1")
	_ = f.SetCellValue("Sheet1", "B7", "Inactivo")
	_ = f.SetCellValue("Sheet1", "F7", false)

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}

	gotRows, gotErrs, gotErr := Read("test.xlsx", buf.Bytes())
	wantRows, wantErrs, wantErr := parseXLSXViaExcelize(buf.Bytes())
	if (gotErr == nil) != (wantErr == nil) {
		t.Fatalf("err = %v, want %v", gotErr, wantErr)
	}
	if !reflect.DeepEqual(gotRows, wantRows) {
		t.Fatalf("rows mismatch:\ngot:  %+v\nwant: %+v", gotRows, wantRows)
	}
	if !reflect.DeepEqual(gotErrs, wantErrs) {
		t.Fatalf("errs mismatch:\ngot:  %+v\nwant: %+v", gotErrs, wantErrs)
	}

	// 2. StreamWriter-generated file (uses inlineStr cells).
	streamData := buildBenchXLSX(t, 200)
	gotRows, gotErrs, gotErr = Read("stream.xlsx", streamData)
	wantRows, wantErrs, wantErr = parseXLSXViaExcelize(streamData)
	if gotErr != nil || wantErr != nil {
		t.Fatalf("stream err got=%v want=%v", gotErr, wantErr)
	}
	if !reflect.DeepEqual(gotRows, wantRows) {
		t.Fatalf("stream rows mismatch: len got=%d want=%d", len(gotRows), len(wantRows))
	}
	if !reflect.DeepEqual(gotErrs, wantErrs) {
		t.Fatalf("stream errs mismatch: got=%+v want=%+v", gotErrs, wantErrs)
	}

	// 3. Invalid zip bytes return "could not open the Excel file".
	if _, _, err := Read("bad.xlsx", []byte("not a zip")); err == nil {
		t.Fatal("want error for invalid xlsx")
	}

	// 4. Empty sheet returns "El archivo está vacío.".
	empty := excelize.NewFile()
	defer empty.Close()
	emptyBuf, err := empty.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Read("empty.xlsx", emptyBuf.Bytes()); err == nil || err.Error() != "El archivo está vacío." {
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
	if _, _, err := parseXLSXViaExcelize(data); err == nil {
		t.Fatal("parseXLSXViaExcelize(sheetless) = nil, want error")
	}
}
