// Package xlsxtest builds minimal XLSX workbooks for tests, so test fixtures
// do not need a spreadsheet library.
package xlsxtest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Workbook is a small in-memory workbook. Only the first sheet is read by the
// spreadsheet package, but all sheets are written so tests can cover files
// with extra sheets.
type Workbook struct {
	sheets        []*sheet
	SharedStrings bool
}

type sheet struct {
	name  string
	cells []cell
}

type cell struct {
	ref   string
	row   int
	col   int
	value any
}

// New returns a workbook with one empty sheet named "Sheet1".
func New() *Workbook {
	wb := &Workbook{}
	wb.NewSheet("Sheet1")
	return wb
}

// NewSheet adds a sheet and returns its index.
func (w *Workbook) NewSheet(name string) int {
	w.sheets = append(w.sheets, &sheet{name: name})
	return len(w.sheets) - 1
}

// SetCell stores value at an A1-style reference in the named sheet.
func (w *Workbook) SetCell(sheetName, ref string, value any) {
	row, col, ok := parseRef(ref)
	if !ok {
		panic(fmt.Sprintf("xlsxtest: invalid cell reference %q", ref))
	}
	for _, s := range w.sheets {
		if s.name == sheetName {
			s.cells = append(s.cells, cell{ref: ref, row: row, col: col, value: value})
			return
		}
	}
	panic(fmt.Sprintf("xlsxtest: missing sheet %q", sheetName))
}

// CellName returns the A1 reference of a 1-based column and row.
func CellName(col, row int) string {
	name := ""
	for col > 0 {
		col--
		name = string(rune('A'+col%26)) + name
		col /= 26
	}
	return name + strconv.Itoa(row)
}

func parseRef(ref string) (row, col int, ok bool) {
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		i++
	}
	if i == 0 || i == len(ref) || col == 0 {
		return 0, 0, false
	}
	row, err := strconv.Atoi(ref[i:])
	if err != nil || row <= 0 {
		return 0, 0, false
	}
	return row, col, true
}

// Bytes writes the workbook as an XLSX zip archive.
func (w *Workbook) Bytes() []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		f, err := zw.Create(name)
		if err != nil {
			panic(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			panic(err)
		}
	}

	var shared []string
	sharedIndex := map[string]int{}
	sharedCount := 0
	if w.SharedStrings {
		for _, s := range w.sheets {
			for _, c := range sortedCells(s) {
				if text, ok := c.value.(string); ok {
					if _, seen := sharedIndex[text]; !seen {
						sharedIndex[text] = len(shared)
						shared = append(shared, text)
					}
					sharedCount++
				}
			}
		}
	}

	if len(shared) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, `<sst count="%d" uniqueCount="%d">`, sharedCount, len(shared))
		for _, text := range shared {
			b.WriteString(`<si><t xml:space="preserve">`)
			escape(&b, text)
			b.WriteString(`</t></si>`)
		}
		b.WriteString(`</sst>`)
		write("xl/sharedStrings.xml", b.String())
	}

	var wb strings.Builder
	wb.WriteString(`<workbook><sheets>`)
	for i, s := range w.sheets {
		fmt.Fprintf(&wb, `<sheet name="%s" sheetId="%d"/>`, escapeString(s.name), i+1)
	}
	wb.WriteString(`</sheets></workbook>`)
	write("xl/workbook.xml", wb.String())

	for i, s := range w.sheets {
		write(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), worksheetXML(s, w.SharedStrings, sharedIndex))
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func worksheetXML(s *sheet, shared bool, sharedIndex map[string]int) string {
	var b strings.Builder
	b.WriteString(`<worksheet><sheetData>`)
	cells := sortedCells(s)
	for i, c := range cells {
		if i == 0 || c.row != cells[i-1].row {
			if i > 0 {
				b.WriteString(`</row>`)
			}
			fmt.Fprintf(&b, `<row r="%d">`, c.row)
		}
		writeCell(&b, c, shared, sharedIndex)
	}
	if len(cells) > 0 {
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

func writeCell(b *strings.Builder, c cell, shared bool, sharedIndex map[string]int) {
	ref := CellName(c.col, c.row)
	switch v := c.value.(type) {
	case nil:
		return
	case string:
		if shared {
			fmt.Fprintf(b, `<c r="%s" t="s"><v>%d</v></c>`, ref, sharedIndex[v])
			return
		}
		fmt.Fprintf(b, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">`, ref)
		escape(b, v)
		b.WriteString(`</t></is></c>`)
	case bool:
		raw := "0"
		if v {
			raw = "1"
		}
		fmt.Fprintf(b, `<c r="%s" t="b"><v>%s</v></c>`, ref, raw)
	case int:
		fmt.Fprintf(b, `<c r="%s"><v>%s</v></c>`, ref, strconv.Itoa(v))
	case int64:
		fmt.Fprintf(b, `<c r="%s"><v>%s</v></c>`, ref, strconv.FormatInt(v, 10))
	case float64:
		fmt.Fprintf(b, `<c r="%s"><v>%s</v></c>`, ref, strconv.FormatFloat(v, 'g', -1, 64))
	default:
		panic(fmt.Sprintf("xlsxtest: unsupported cell value %T", c.value))
	}
}

func sortedCells(s *sheet) []cell {
	cells := append([]cell(nil), s.cells...)
	sort.SliceStable(cells, func(i, j int) bool {
		if cells[i].row != cells[j].row {
			return cells[i].row < cells[j].row
		}
		return cells[i].col < cells[j].col
	})
	return cells
}

func escape(b *strings.Builder, text string) {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(text)); err != nil {
		panic(err)
	}
	b.Write(buf.Bytes())
}

func escapeString(text string) string {
	var b strings.Builder
	escape(&b, text)
	return b.String()
}
