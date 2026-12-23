// Package spreadsheet reads an uploaded price list, CSV or Excel, into
// normalized rows. Everything about the file ends here: encodings,
// delimiters, cell types, header names, and which row of the file a problem
// is on. Messages are in Spanish because the wholesaler reads them as they are.
package spreadsheet

import (
	"path"
	"strings"
)

// RowError describes one rejected row. Row is its number in the file, counting
// blank ones, so it is the number Excel shows beside it.
type RowError struct {
	Row     int64  `json:"row"`
	SKU     string `json:"sku,omitempty"`
	Message string `json:"message"`
}

// Row is one normalized data row from a price-list spreadsheet. Pointer
// fields stay nil when the column was empty, so updates can tell "leave the
// stored value alone" apart from "clear it".
type Row struct {
	Row          int64
	SKU          string
	Name         string
	Description  *string
	Category     *string
	StockStatus  *string
	Active       *bool
	TierLabel    string
	UnitsPerPack int64
	MinPacks     int64
	PriceCents   *int64
	// PackPriceCents is the closed price of the whole pack. It wins over
	// PriceCents when a row has both, because it is the exact one.
	PackPriceCents *int64
}

// FileError reports a file with no rows to read. Message says why in words
// meant for whoever uploaded it.
type FileError struct {
	Message string
	Err     error
}

func (e *FileError) Error() string { return e.Message }

func (e *FileError) Unwrap() error { return e.Err }

var errEmpty = &FileError{Message: "El archivo está vacío."}

// Read parses the file, choosing the format by its name's extension. The
// first non-blank row is the header, and SKU and name columns are required.
// A bad value rejects only its own row, as a RowError, and blank rows are
// skipped. Any other failure is a *FileError. data must not change afterwards:
// the rows reference it.
func Read(filename string, data []byte) ([]Row, []RowError, error) {
	if strings.EqualFold(path.Ext(filename), ".xlsx") {
		return readXLSX(data)
	}
	return readCSV(data)
}

// table turns a file's rows of cells, header first, into normalized rows.
type table struct {
	columns columnIndex
	headed  bool
	rows    []Row
	errs    []RowError
	arenas  arenas
	hint    int
}

func newTable(hint int) *table {
	return &table{hint: min(max(hint, 0), 1<<18)}
}

func (t *table) setColumns(columns columnIndex) {
	t.columns, t.headed = columns, true
	t.rows = make([]Row, 0, t.hint)
	t.arenas = newArenas(t.hint)
}

// feed takes the file's next row. The caller may reuse cells afterwards.
func (t *table) feed(number int64, cells []cell) error {
	if !anyNonEmpty(cells) {
		return nil
	}
	if !t.headed {
		columns, err := columnsFor(cells)
		if err != nil {
			return err
		}
		t.setColumns(columns)
		return nil
	}
	row, message := parseRow(cells, t.columns, &t.arenas, number)
	if message != "" {
		t.errs = append(t.errs, RowError{Row: number, SKU: cellAt(cells, t.columns.sku), Message: message})
		return nil
	}
	t.rows = append(t.rows, row)
	return nil
}

func (t *table) finish() ([]Row, []RowError, error) {
	if !t.headed {
		return nil, nil, errEmpty
	}
	if len(t.rows) == 0 {
		return nil, t.errs, nil
	}
	return t.rows, t.errs, nil
}
