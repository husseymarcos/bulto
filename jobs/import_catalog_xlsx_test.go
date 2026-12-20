package jobs

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"

	"app/internal/catalog"
)

func parseXLSXViaExcelize(data []byte) ([]catalog.ImportRow, []catalog.RowError, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, err
	}
	raw, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, nil, err
	}
	return catalog.ParseImportRows(raw)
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

	gotRows, gotErrs, gotErr := parseStoredImport(buf.Bytes(), "imports/test.xlsx")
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
	gotRows, gotErrs, gotErr = parseStoredImport(streamData, "imports/stream.xlsx")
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
	if _, _, err := parseStoredImport([]byte("not a zip"), "imports/bad.xlsx"); err == nil {
		t.Fatal("want error for invalid xlsx")
	}

	// 4. Empty sheet returns "the file has no header row".
	empty := excelize.NewFile()
	defer empty.Close()
	emptyBuf, err := empty.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseStoredImport(emptyBuf.Bytes(), "imports/empty.xlsx"); err == nil || err.Error() != "the file has no header row" {
		t.Fatalf("empty xlsx err = %v, want 'the file has no header row'", err)
	}
}
