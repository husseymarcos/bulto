package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// RowError describes one rejected spreadsheet row. Row is the spreadsheet row
// number (the header is row 1, so the first data row is 2).
type RowError struct {
	Row     int64  `json:"row"`
	SKU     string `json:"sku,omitempty"`
	Message string `json:"message"`
}

// ImportRow is one normalized data row from a price-list spreadsheet. Pointer
// fields stay nil when the column was empty, so updates can tell "leave the
// stored value alone" apart from "clear it".
type ImportRow struct {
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
}

// Cell is one spreadsheet cell. Number marks a cell the spreadsheet stored
// as a number, whose Text is a plain decimal with a '.' separator. Every
// other cell is text somebody typed, where "12.125" means twelve thousand.
type Cell struct {
	Text   string
	Number bool
}

// ParsePriceText converts a spreadsheet price to integer cents. It accepts
// LATAM ("1.234,56") and US ("1,234.56") grouping, an optional "$" or "US$"
// prefix, and plain integers ("850" means 850.00). A lone separator followed
// by exactly three digits reads as a thousands group ("1.234" is 1234), never
// as three decimal places; money never carries more than two decimal digits.
// Empty text returns present=false.
func ParsePriceText(text string) (cents int64, present bool, err error) {
	s := trimSpaceFast(text)
	if s == "" {
		return 0, false, nil
	}
	if len(s) >= 3 && lowerASCII(s[0]) == 'u' && lowerASCII(s[1]) == 's' && s[2] == '$' {
		s = trimSpaceFast(s[3:])
	} else if s[0] == '$' {
		s = trimSpaceFast(s[1:])
	}
	if s == "" {
		return 0, false, fmt.Errorf("price %q has no amount", text)
	}
	if s[0] == '-' {
		return 0, false, fmt.Errorf("price %q must not be negative", text)
	}
	total, err := priceCents(s)
	if err != nil {
		if errors.Is(err, errPriceOutOfRange) {
			return 0, false, fmt.Errorf("price %q is out of range", text)
		}
		return 0, false, fmt.Errorf("price %q: %w", text, err)
	}
	return total, true, nil
}

// parseNumberPrice converts a number cell to integer cents, rounding halves
// up: a computed 12.125 is 12.13.
func parseNumberPrice(text string) (int64, error) {
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("price %q must not be negative", text)
	}
	whole, frac, _ := strings.Cut(text, ".")
	if !allDigits(whole) || (frac != "" && !allDigits(frac)) {
		return 0, fmt.Errorf("price %q: %w", text, errNotNumber)
	}
	padded := frac + "000"
	var acc priceAcc
	acc.addString(whole)
	acc.addString(padded[:2])
	cents, err := acc.result()
	if err == nil && padded[2] >= '5' {
		if cents == math.MaxInt64 {
			err = errPriceOutOfRange
		}
		cents++
	}
	if err != nil {
		return 0, fmt.Errorf("price %q is out of range", text)
	}
	return cents, nil
}

func priceCell(cells []Cell, idx int) (cents int64, present bool, err error) {
	if idx < 0 || idx >= len(cells) {
		return 0, false, nil
	}
	if cells[idx].Number {
		cents, err = parseNumberPrice(cells[idx].Text)
		return cents, err == nil, err
	}
	return ParsePriceText(cellAt(cells, idx))
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

var (
	errNotNumber       = errors.New("not a number")
	errInvalidGrouping = errors.New("invalid grouping")
	errTooManyDecimals = errors.New("more than two decimal digits")
	errPriceOutOfRange = errors.New("price out of range")
)

// priceCents validates s (prefix already stripped) and returns integer
// cents, accumulating digits without allocating. Validation order and inner
// error texts match the previous split-then-parse implementation exactly.
func priceCents(s string) (int64, error) {
	// One scan locates both separators; the rightmost one is decimal.
	lastDot, lastComma := -1, -1
	dotCount, commaCount := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '.':
			lastDot = i
			dotCount++
		case ',':
			lastComma = i
			commaCount++
		}
	}
	decimal := byte(0)
	sepCount := 0
	switch {
	case lastDot >= 0 && lastComma >= 0:
		if lastDot > lastComma {
			decimal, sepCount = '.', dotCount
		} else {
			decimal, sepCount = ',', commaCount
		}
	case lastComma >= 0:
		decimal, sepCount = ',', commaCount
	case lastDot >= 0:
		decimal, sepCount = '.', dotCount
	}
	var acc priceAcc
	if decimal == 0 {
		if !allDigits(s) {
			return 0, errNotNumber
		}
		acc.addString(s)
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	if sepCount > 1 {
		// Repeated decimal separator: every group must be a thousands group.
		if !validGroupsSep(s, decimal) {
			return 0, errInvalidGrouping
		}
		for i := 0; i < len(s); i++ {
			if s[i] != decimal {
				acc.add(s[i])
			}
		}
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	decimalPos := lastDot
	if decimal == ',' {
		decimalPos = lastComma
	}
	intPart := s[:decimalPos]
	tail := s[decimalPos+1:]
	if intPart == "" || !allDigits(tail) {
		return 0, errNotNumber
	}
	// The other separator, when present, is a thousands separator in the
	// integer part. A lone separator with three trailing digits and a short
	// integer part is a thousands group, not three decimal places. Group
	// validity is recorded during this scan (validGroupsSep semantics for
	// intPart) but only applied after the too-many-decimals check, exactly
	// as before.
	other := otherSep(decimal)
	otherCount := 0
	digitLen := 0
	segLen := 0
	groupingBad := false
	for i := 0; i < len(intPart); i++ {
		c := intPart[i]
		if c == other {
			if otherCount == 0 {
				if segLen == 0 || segLen > 3 {
					groupingBad = true
				}
			} else if segLen != 3 {
				groupingBad = true
			}
			otherCount++
			segLen = 0
			continue
		}
		if c < '0' || c > '9' {
			return 0, errInvalidGrouping
		}
		acc.add(c)
		digitLen++
		segLen++
	}
	if otherCount > 0 && segLen != 3 {
		groupingBad = true
	}
	if digitLen == 0 {
		return 0, errInvalidGrouping
	}
	if otherCount == 0 && len(tail) == 3 && digitLen <= 3 {
		acc.addString(tail)
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	if len(tail) > 2 {
		return 0, errTooManyDecimals
	}
	if groupingBad {
		return 0, errInvalidGrouping
	}
	acc.addString(tail)
	if len(tail) == 1 {
		acc.add('0')
	}
	return acc.result()
}

type priceAcc struct {
	v        int64
	overflow bool
}

func (a *priceAcc) add(c byte) {
	if a.overflow {
		return
	}
	d := int64(c - '0')
	if a.v > (math.MaxInt64-d)/10 {
		a.overflow = true
		return
	}
	a.v = a.v*10 + d
}

func (a *priceAcc) addString(s string) {
	for i := 0; i < len(s); i++ {
		a.add(s[i])
	}
}

func (a *priceAcc) result() (int64, error) {
	if a.overflow {
		return 0, errPriceOutOfRange
	}
	return a.v, nil
}

func otherSep(decimal byte) byte {
	if decimal == '.' {
		return ','
	}
	return '.'
}

func validGroupsSep(s string, sep byte) bool {
	groups := 0
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == sep {
			seg := s[start:i]
			groups++
			if !allDigits(seg) {
				return false
			}
			if groups == 1 {
				if len(seg) > 3 {
					return false
				}
			} else if len(seg) != 3 {
				return false
			}
			start = i + 1
		}
	}
	return groups > 1
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

var importColumns = map[string]string{
	"sku": "sku", "name": "name", "nombre": "name",
	"description": "description", "descripcion": "description", "descripción": "description",
	"category": "category", "categoria": "category", "categoría": "category",
	"stock_status": "stock_status", "stock": "stock_status", "estado": "stock_status",
	"active": "active", "activo": "active",
	"tier_label": "tier_label", "tier": "tier_label", "presentacion": "tier_label", "presentación": "tier_label",
	"units_per_pack": "units_per_pack", "unidades_por_pack": "units_per_pack", "unidades": "units_per_pack",
	"min_packs": "min_packs", "packs_minimos": "min_packs", "minimos": "min_packs",
	"price": "price", "precio": "price", "unit_price": "price", "precio_unitario": "price",
}

// ParseImportRows normalizes raw spreadsheet rows (header first) into import
// rows. A missing required column is fatal. Invalid values reject only their
// own row and are reported in RowErrors; blank rows are skipped silently.
func ParseImportRows(all [][]Cell) ([]ImportRow, []RowError, error) {
	headerAt := -1
	for i, row := range all {
		if anyNonEmpty(row) {
			headerAt = i
			break
		}
	}
	if headerAt < 0 {
		return nil, nil, fmt.Errorf("the file has no header row")
	}
	columns, err := importColumnsFor(all[headerAt])
	if err != nil {
		return nil, nil, err
	}
	available := len(all) - headerAt - 1
	hint := min(available, 1<<18)
	rows := make([]ImportRow, 0, hint)
	arenas := newImportArenas(hint)
	var errs []RowError
	for i := headerAt + 1; i < len(all); i++ {
		cells := all[i]
		if !anyNonEmpty(cells) {
			continue
		}
		parsed, rowErr := parseImportRow(cells, columns, &arenas, int64(i+1))
		if rowErr != nil {
			errs = append(errs, *rowErr)
			continue
		}
		rows = append(rows, parsed)
	}
	if len(rows) == 0 {
		rows = nil
	}
	return rows, errs, nil
}

// ImportRowParser incrementally normalizes spreadsheet rows without requiring
// the caller to materialize a full [][]Cell table first. Its output and
// errors match ParseImportRows identically.
type ImportRowParser struct {
	columns    importColumnIdx
	haveHeader bool
	rows       []ImportRow
	errs       []RowError
	arenas     importArenas
	hint       int
}

// NewImportRowParser creates a streaming parser with an optional row-count hint.
func NewImportRowParser(hint int) *ImportRowParser {
	return &ImportRowParser{hint: min(max(hint, 0), 1<<18)}
}

// Feed processes one 1-based spreadsheet row. The caller may reuse the cells
// slice after Feed returns (the cells' text must remain immutable).
func (p *ImportRowParser) Feed(rowNumber int64, cells []Cell) error {
	if !anyNonEmpty(cells) {
		return nil
	}
	if !p.haveHeader {
		cols, err := importColumnsFor(cells)
		if err != nil {
			return err
		}
		p.columns = cols
		p.haveHeader = true
		p.rows = make([]ImportRow, 0, p.hint)
		p.arenas = newImportArenas(p.hint)
		return nil
	}
	parsed, rowErr := parseImportRow(cells, p.columns, &p.arenas, rowNumber)
	if rowErr != nil {
		p.errs = append(p.errs, *rowErr)
	} else {
		p.rows = append(p.rows, parsed)
	}
	return nil
}

// Finish completes parsing and returns the normalized rows and row errors,
// or an error if no header row was seen.
func (p *ImportRowParser) Finish() ([]ImportRow, []RowError, error) {
	if !p.haveHeader {
		return nil, nil, fmt.Errorf("the file has no header row")
	}
	if len(p.rows) == 0 {
		p.rows = nil
	}
	return p.rows, p.errs, nil
}

// importColumnsFor maps a header row to column indexes. A missing required
// column is fatal, matching ParseImportRows.
func importColumnsFor(header []Cell) (importColumnIdx, error) {
	columns := importColumnIdx{
		sku: -1, name: -1, description: -1, category: -1, stockStatus: -1,
		active: -1, tierLabel: -1, unitsPerPack: -1, minPacks: -1, price: -1,
	}
	for i, cell := range header {
		key := strings.ToLower(strings.TrimSpace(cell.Text))
		if field, ok := importColumns[key]; ok {
			columns.set(field, i)
		}
	}
	if columns.sku < 0 {
		return columns, fmt.Errorf("missing required column %q", "sku")
	}
	if columns.name < 0 {
		return columns, fmt.Errorf("missing required column %q", "name")
	}
	return columns, nil
}

// importArenas backs every pointer field of the parsed rows with one
// allocation per value kind instead of one allocation per field. Slots are
// never mutated after being appended, so pointers taken from an arena stay
// valid and keep their value for the life of the returned rows.
type importArenas struct {
	strs  []string
	bools []bool
	cents []int64
}

func newImportArenas(capacity int) importArenas {
	return importArenas{
		strs:  make([]string, 0, capacity*3),
		bools: make([]bool, 0, capacity),
		cents: make([]int64, 0, capacity),
	}
}

func (a *importArenas) strPtr(v string) *string {
	a.strs = append(a.strs, v)
	return &a.strs[len(a.strs)-1]
}

func (a *importArenas) boolPtr(v bool) *bool {
	a.bools = append(a.bools, v)
	return &a.bools[len(a.bools)-1]
}

func (a *importArenas) centsPtr(v int64) *int64 {
	a.cents = append(a.cents, v)
	return &a.cents[len(a.cents)-1]
}

type importColumnIdx struct {
	sku, name, description, category, stockStatus int
	active, tierLabel, unitsPerPack, minPacks     int
	price                                         int
}

func (c *importColumnIdx) set(field string, idx int) {
	switch field {
	case "sku":
		if c.sku < 0 {
			c.sku = idx
		}
	case "name":
		if c.name < 0 {
			c.name = idx
		}
	case "description":
		if c.description < 0 {
			c.description = idx
		}
	case "category":
		if c.category < 0 {
			c.category = idx
		}
	case "stock_status":
		if c.stockStatus < 0 {
			c.stockStatus = idx
		}
	case "active":
		if c.active < 0 {
			c.active = idx
		}
	case "tier_label":
		if c.tierLabel < 0 {
			c.tierLabel = idx
		}
	case "units_per_pack":
		if c.unitsPerPack < 0 {
			c.unitsPerPack = idx
		}
	case "min_packs":
		if c.minPacks < 0 {
			c.minPacks = idx
		}
	case "price":
		if c.price < 0 {
			c.price = idx
		}
	}
}

// trimSpaceFast is strings.TrimSpace with an identity fast path: when both
// ends are ASCII graphic bytes, no Unicode space can be trimmed.
func trimSpaceFast(s string) string {
	if s == "" {
		return s
	}
	if b0, b1 := s[0], s[len(s)-1]; b0 > ' ' && b0 < 0x7f && b1 > ' ' && b1 < 0x7f {
		return s
	}
	return strings.TrimSpace(s)
}

func cellAt(cells []Cell, idx int) string {
	if idx < 0 || idx >= len(cells) {
		return ""
	}
	return trimSpaceFast(cells[idx].Text)
}

func parseImportRow(cells []Cell, columns importColumnIdx, arenas *importArenas, rowNumber int64) (ImportRow, *RowError) {
	row := ImportRow{
		Row: rowNumber, SKU: cellAt(cells, columns.sku), Name: cellAt(cells, columns.name),
		TierLabel: cellAt(cells, columns.tierLabel), UnitsPerPack: 1, MinPacks: 1,
	}
	sku := row.SKU
	fail := func(message string) (ImportRow, *RowError) {
		return ImportRow{}, &RowError{Row: rowNumber, SKU: sku, Message: message}
	}
	if row.SKU == "" {
		return fail("sku is required")
	}
	if row.Name == "" {
		return fail("name is required")
	}
	if v := cellAt(cells, columns.description); v != "" {
		row.Description = arenas.strPtr(v)
	}
	if v := cellAt(cells, columns.category); v != "" {
		row.Category = arenas.strPtr(v)
	}
	if v := cellAt(cells, columns.stockStatus); v != "" {
		if canon, ok := matchStockStatus(v); ok {
			row.StockStatus = arenas.strPtr(canon)
		} else {
			return fail(fmt.Sprintf("stock_status %q must be in_stock, low_stock or out_of_stock", strings.ToLower(v)))
		}
	}
	if v := cellAt(cells, columns.active); v != "" {
		b, err := parseActive(v)
		if err != nil {
			return fail(err.Error())
		}
		row.Active = arenas.boolPtr(b)
	}
	if row.TierLabel == "" {
		row.TierLabel = "Unidad"
	}
	var err error
	row.UnitsPerPack, err = parsePackCount(cellAt(cells, columns.unitsPerPack), row.UnitsPerPack)
	if err != nil {
		return fail(err.Error())
	}
	row.MinPacks, err = parsePackCount(cellAt(cells, columns.minPacks), row.MinPacks)
	if err != nil {
		return fail(err.Error())
	}
	if cents, present, perr := priceCell(cells, columns.price); perr != nil {
		return fail(perr.Error())
	} else if present {
		row.PriceCents = arenas.centsPtr(cents)
	}
	return row, nil
}

// matchStockStatus compares ASCII case-insensitively without allocating and
// falls back to full Unicode lowercasing for non-ASCII input, exactly like
// strings.ToLower would.
func matchStockStatus(v string) (string, bool) {
	if !isASCII(v) {
		switch lv := strings.ToLower(v); lv {
		case "in_stock", "low_stock", "out_of_stock":
			return lv, true
		}
		return "", false
	}
	switch len(v) {
	case 8:
		if equalLowerASCII(v, "in_stock") {
			return "in_stock", true
		}
	case 9:
		if equalLowerASCII(v, "low_stock") {
			return "low_stock", true
		}
	case 12:
		if equalLowerASCII(v, "out_of_stock") {
			return "out_of_stock", true
		}
	}
	return "", false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func equalLowerASCII(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if lowerASCII(s[i]) != lower[i] {
			return false
		}
	}
	return true
}

func parseActive(v string) (bool, error) {
	s := trimSpaceFast(v)
	if isASCII(s) {
		switch len(s) {
		case 1:
			if s == "1" {
				return true, nil
			}
			if s == "0" {
				return false, nil
			}
		case 2:
			if equalLowerASCII(s, "si") {
				return true, nil
			}
			if equalLowerASCII(s, "no") {
				return false, nil
			}
		case 3:
			if equalLowerASCII(s, "yes") {
				return true, nil
			}
		case 4:
			if equalLowerASCII(s, "true") {
				return true, nil
			}
		case 5:
			if equalLowerASCII(s, "false") {
				return false, nil
			}
		}
		return false, fmt.Errorf("active %q must be true or false", v)
	}
	switch strings.ToLower(s) {
	case "true", "1", "si", "sí", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	}
	return false, fmt.Errorf("active %q must be true or false", v)
}

func parsePackCount(v string, fallback int64) (int64, error) {
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 || n > 2147483647 {
		return 0, fmt.Errorf("pack count %q must be a whole number between 1 and 2147483647", v)
	}
	return n, nil
}

func textCells(cells []Cell, texts []string) []Cell {
	for _, text := range texts {
		cells = append(cells, Cell{Text: text})
	}
	return cells
}

func anyNonEmpty(cells []Cell) bool {
	for _, c := range cells {
		if hasNonSpace(c.Text) {
			return true
		}
	}
	return false
}

func hasNonSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case b == ' ' || b == '\t' || b == '\n' || b == '\v' || b == '\f' || b == '\r':
			continue
		case b >= 0x80:
			return strings.TrimSpace(s) != ""
		default:
			return true
		}
	}
	return false
}

// csvParallelThreshold is the unquoted-CSV remainder size (after the header
// line) at or above which ParseImportCSV splits parsing across workers.
// A var so tests can lower it to exercise the parallel path on small inputs.
var csvParallelThreshold = 1 << 20

var csvNewline = []byte{'\n'}

// ParseImportCSV parses CSV bytes straight into import rows, with the same
// output and errors as ReadCSVRows followed by ParseImportRows. Both
// unquoted and single-line quoted records parse in one pass without
// materializing a [][]string table, and large inputs split across parallel
// line ranges merged in file order so the result is identical for any
// worker count. Inputs with multiline quoted fields or CSV syntax errors
// fall back to streaming encoding/csv so every edge case and error message
// matches the standard library exactly. data must not be mutated
// afterwards: returned strings reference it.
func ParseImportCSV(data []byte) ([]ImportRow, []RowError, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	delim := byte(',')
	if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		delim = ';'
	}
	if len(data) == 0 {
		return nil, nil, fmt.Errorf("the file is empty")
	}
	// Zero-copy view: fields are substrings of data (never mutated here).
	text := unsafe.String(unsafe.SliceData(data), len(data))
	// Phase 1: find the header row (first record with a non-space cell).
	var columns importColumnIdx
	recordsSeen := 0
	dataStart := -1
	fields := make([]Cell, 0, 16)
	var slab quoteSlab
	for pos := 0; pos < len(data) && dataStart < 0; {
		lineEnd, next := csvLineBounds(data, pos, len(data))
		if lineEnd == pos {
			pos = next
			continue
		}
		recordsSeen++
		var ok bool
		fields, ok = splitCSVLineAny(data, text, delim, pos, lineEnd, fields[:0], &slab)
		if !ok {
			return parseImportCSVFallback(data, delim)
		}
		if !anyNonEmpty(fields) {
			pos = next
			continue
		}
		cols, err := importColumnsFor(fields)
		if err != nil {
			if bytes.IndexByte(data[next:], '"') >= 0 {
				if csvErr := validateCSV(data, delim); csvErr != nil {
					return nil, nil, csvErr
				}
			}
			return nil, nil, err
		}
		columns = cols
		dataStart = next
	}
	if dataStart < 0 {
		if recordsSeen == 0 {
			return nil, nil, fmt.Errorf("the file is empty")
		}
		return nil, nil, fmt.Errorf("the file has no header row")
	}
	headerRecords := int64(recordsSeen)
	// Phase 2: parse the data lines, in one range or parallel ranges.
	starts := csvRangeStarts(data, dataStart)
	if len(starts) == 1 {
		rows, errs, _, ok := parseImportCSVRange(data, text, delim, columns, dataStart, len(data))
		if !ok {
			return parseImportCSVFallback(data, delim)
		}
		offsetImportRows(rows, errs, headerRecords)
		if len(rows) == 0 {
			rows = nil
		}
		return rows, errs, nil
	}
	type rangeResult struct {
		rows    []ImportRow
		errs    []RowError
		records int64
		ok      bool
	}
	results := make([]rangeResult, len(starts))
	var wg sync.WaitGroup
	for i, start := range starts {
		end := len(data)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		wg.Add(1)
		go func(i, start, end int) {
			defer wg.Done()
			rows, errs, records, ok := parseImportCSVRange(data, text, delim, columns, start, end)
			results[i] = rangeResult{rows, errs, records, ok}
		}(i, start, end)
	}
	wg.Wait()
	for _, r := range results {
		if !r.ok {
			return parseImportCSVFallback(data, delim)
		}
	}
	totalRows, totalErrs := 0, 0
	for _, r := range results {
		totalRows += len(r.rows)
		totalErrs += len(r.errs)
	}
	rows := make([]ImportRow, 0, totalRows)
	var errs []RowError
	if totalErrs > 0 {
		errs = make([]RowError, 0, totalErrs)
	}
	base := headerRecords
	for _, r := range results {
		offsetImportRows(r.rows, r.errs, base)
		rows = append(rows, r.rows...)
		errs = append(errs, r.errs...)
		base += r.records
	}
	if len(rows) == 0 {
		rows = nil
	}
	return rows, errs, nil
}

// parseImportCSVFallback streams data through encoding/csv directly into
// parseImportRow without materializing a [][]string table. Used when the
// input contains multiline quoted fields or CSV syntax errors.
func parseImportCSVFallback(data []byte, delim byte) ([]ImportRow, []RowError, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = rune(delim)
	reader.ReuseRecord = true

	var (
		columns    importColumnIdx
		haveHeader bool
		records    int64
		rows       []ImportRow
		errs       []RowError
		arenas     importArenas
		rec        []Cell
	)
	for {
		texts, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		records++
		rec = textCells(rec[:0], texts)
		if !haveHeader {
			if !anyNonEmpty(rec) {
				continue
			}
			cols, err := importColumnsFor(rec)
			if err != nil {
				for {
					if _, rerr := reader.Read(); rerr == io.EOF {
						return nil, nil, err
					} else if rerr != nil {
						return nil, nil, rerr
					}
				}
			}
			columns = cols
			haveHeader = true
			hint := min(bytes.Count(data, csvNewline)+1, 1<<18)
			rows = make([]ImportRow, 0, hint)
			arenas = newImportArenas(hint)
			continue
		}
		if !anyNonEmpty(rec) {
			continue
		}
		parsed, rowErr := parseImportRow(rec, columns, &arenas, records)
		if rowErr != nil {
			errs = append(errs, *rowErr)
		} else {
			rows = append(rows, parsed)
		}
	}
	if records == 0 {
		return nil, nil, fmt.Errorf("the file is empty")
	}
	if !haveHeader {
		return nil, nil, fmt.Errorf("the file has no header row")
	}
	if len(rows) == 0 {
		rows = nil
	}
	return rows, errs, nil
}

// validateCSV drains data through encoding/csv to surface any CSV syntax
// error that ReadAll would report before ParseImportRows inspects the header.
func validateCSV(data []byte, delim byte) error {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = rune(delim)
	reader.ReuseRecord = true
	for {
		_, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// quoteSlab backs unescaped quoted fields (those containing doubled quotes "")
// in fixed-capacity byte slabs so previously returned strings are never
// invalidated by slice growth.
type quoteSlab struct {
	buf []byte
}

func (s *quoteSlab) unescape(src []byte) string {
	// Upper bound on unescaped length is len(src).
	if cap(s.buf)-len(s.buf) < len(src) {
		size := max(64<<10, len(src))
		s.buf = make([]byte, 0, size)
	}
	start := len(s.buf)
	for i := 0; i < len(src); i++ {
		c := src[i]
		s.buf = append(s.buf, c)
		if c == '"' {
			i++ // skip the second quote of ""
		}
	}
	out := s.buf[start:len(s.buf)]
	return unsafe.String(unsafe.SliceData(out), len(out))
}

// splitCSVLineAny splits a line that may contain single-line quoted fields.
// Lines without any '"' go straight to splitCSVLine. Returns ok=false when
// the line has a multiline/unclosed quote, a bare quote in an unquoted field,
// or trailing characters after a closing quote.
func splitCSVLineAny(data []byte, text string, delim byte, start, lineEnd int, fields []Cell, slab *quoteSlab) ([]Cell, bool) {
	if bytes.IndexByte(data[start:lineEnd], '"') < 0 {
		return splitCSVLine(data, text, delim, start, lineEnd, fields), true
	}
	return splitCSVLineQuoted(data, text, delim, start, lineEnd, fields, slab)
}

// splitCSVLineQuoted splits one line containing at least one '"' according to
// encoding/csv rules (TrimLeadingSpace=true, LazyQuotes=false).
func splitCSVLineQuoted(data []byte, text string, delim byte, start, lineEnd int, fields []Cell, slab *quoteSlab) ([]Cell, bool) {
	for {
		fs := start
		if fs < lineEnd && (data[fs] <= ' ' || data[fs] >= 0x80) {
			fs = trimLeadingSpace(data, start, lineEnd)
		}
		if fs < lineEnd && data[fs] == '"' {
			contentStart := fs + 1
			hasEscaped := false
			i := contentStart
			for {
				q := bytes.IndexByte(data[i:lineEnd], '"')
				if q < 0 {
					// Unclosed quote (multiline field or ErrQuote).
					return fields, false
				}
				q += i
				if q+1 < lineEnd && data[q+1] == '"' {
					hasEscaped = true
					i = q + 2
					continue
				}
				// Closing quote at q: must be followed by delim or lineEnd.
				if q+1 < lineEnd && data[q+1] != delim {
					return fields, false
				}
				if hasEscaped {
					fields = append(fields, Cell{Text: slab.unescape(data[contentStart:q])})
				} else {
					fields = append(fields, Cell{Text: text[contentStart:q]})
				}
				if q+1 == lineEnd {
					return fields, true
				}
				start = q + 2
				break
			}
			continue
		}
		end := lineEnd
		if i := bytes.IndexByte(data[fs:lineEnd], delim); i >= 0 {
			end = fs + i
		}
		if bytes.IndexByte(data[fs:end], '"') >= 0 {
			return fields, false
		}
		fields = append(fields, Cell{Text: text[fs:end]})
		if end == lineEnd {
			return fields, true
		}
		start = end + 1
	}
}

// offsetImportRows shifts locally numbered rows/errors to file row numbers.
func offsetImportRows(rows []ImportRow, errs []RowError, base int64) {
	if base == 0 {
		return
	}
	for i := range rows {
		rows[i].Row += base
	}
	for i := range errs {
		errs[i].Row += base
	}
}

// csvLineBounds returns the end (excluding '\n', and a preceding '\r') and
// the next line start for the line beginning at pos, bounded by end.
func csvLineBounds(data []byte, pos, end int) (lineEnd, next int) {
	lineEnd, next = end, end
	if nl := bytes.IndexByte(data[pos:end], '\n'); nl >= 0 {
		lineEnd = pos + nl
		next = lineEnd + 1
	}
	if lineEnd > pos && data[lineEnd-1] == '\r' {
		lineEnd--
	}
	return lineEnd, next
}

// splitCSVLine fills fields with the line's fields (leading spaces trimmed),
// reusing the caller's buffer.
func splitCSVLine(data []byte, text string, delim byte, start, lineEnd int, fields []Cell) []Cell {
	for {
		end := lineEnd
		if i := bytes.IndexByte(data[start:lineEnd], delim); i >= 0 {
			end = start + i
		}
		fs := start
		if fs >= end || data[fs] <= ' ' || data[fs] >= 0x80 {
			fs = trimLeadingSpace(data, start, end)
		}
		fields = append(fields, Cell{Text: text[fs:end]})
		if end == lineEnd {
			return fields
		}
		start = end + 1
	}
}

// csvRangeStarts returns line-aligned range starts partitioning
// data[start:] into at most GOMAXPROCS (capped at 8) roughly equal ranges,
// or a single start when the remainder is small.
func csvRangeStarts(data []byte, start int) []int {
	remaining := len(data) - start
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if remaining < csvParallelThreshold || workers <= 1 {
		return []int{start}
	}
	target := remaining / workers
	starts := []int{start}
	for i := 1; i < workers; i++ {
		at := start + i*target
		if at >= len(data) {
			break
		}
		nl := bytes.IndexByte(data[at:], '\n')
		if nl < 0 {
			break
		}
		if b := at + nl + 1; b > starts[len(starts)-1] && b < len(data) {
			starts = append(starts, b)
		}
	}
	return starts
}

// parseImportCSVRange parses data lines in [start, end) into import rows
// numbered locally from 1; the caller offsets them to file row numbers.
// It also returns the range's record count (non-blank lines) and ok=false
// when a line requires the encoding/csv fallback (multiline quote or syntax
// error).
func parseImportCSVRange(data []byte, text string, delim byte, columns importColumnIdx, start, end int) ([]ImportRow, []RowError, int64, bool) {
	hint := min(bytes.Count(data[start:end], csvNewline)+1, 1<<18)
	rows := make([]ImportRow, 0, hint)
	arenas := newImportArenas(hint)
	var errs []RowError
	var records int64
	fields := make([]Cell, 0, 16)
	var slab quoteSlab
	for pos := start; pos < end; {
		lineEnd, next := csvLineBounds(data, pos, end)
		if lineEnd == pos {
			pos = next
			continue
		}
		records++
		var ok bool
		fields, ok = splitCSVLineAny(data, text, delim, pos, lineEnd, fields[:0], &slab)
		if !ok {
			return nil, nil, 0, false
		}
		if !anyNonEmpty(fields) {
			pos = next
			continue
		}
		parsed, rowErr := parseImportRow(fields, columns, &arenas, records)
		if rowErr != nil {
			errs = append(errs, *rowErr)
		} else {
			rows = append(rows, parsed)
		}
		pos = next
	}
	return rows, errs, records, true
}

// ReadCSVRows reads a CSV file, sniffing a semicolon delimiter from the
// header line (common in LATAM Excel exports).
func ReadCSVRows(r io.Reader) ([][]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	delim := byte(',')
	if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		delim = ';'
	}
	if rows, ok := readCSVSimple(data, delim); ok {
		if len(rows) == 0 {
			return nil, fmt.Errorf("the file is empty")
		}
		return rows, nil
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = rune(delim)
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("the file is empty")
	}
	return rows, nil
}

// readCSVSimple parses CSV with no quote characters anywhere, matching
// encoding/csv with FieldsPerRecord=-1 and TrimLeadingSpace=true: blank
// lines are skipped, a CR before LF (or a trailing CR at EOF) is dropped,
// and leading Unicode spaces are trimmed from each field. Fields are
// substrings of one string copy of the input, so no per-field allocation
// happens. It reports false when any '"' is present, leaving quoted input
// to encoding/csv.
func readCSVSimple(data []byte, delim byte) ([][]string, bool) {
	if bytes.IndexByte(data, '"') >= 0 {
		return nil, false
	}
	text := string(data)
	delimBytes := []byte{delim}
	lineBounds := func(pos int) (line []byte, lineEnd, next int) {
		if nl := bytes.IndexByte(data[pos:], '\n'); nl >= 0 {
			lineEnd = pos + nl
			next = lineEnd + 1
		} else {
			lineEnd = len(data)
			next = len(data)
		}
		line = data[pos:lineEnd]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
			lineEnd--
		}
		return line, lineEnd, next
	}
	// First pass counts records and fields so every record slice can share
	// one backing array instead of allocating per record.
	nrecords, nfields := 0, 0
	for pos := 0; pos < len(data); {
		line, _, next := lineBounds(pos)
		if len(line) > 0 {
			nrecords++
			nfields += 1 + bytes.Count(line, delimBytes)
		}
		pos = next
	}
	rows := make([][]string, 0, nrecords)
	all := make([]string, nfields)
	off := 0
	for pos := 0; pos < len(data); {
		line, lineEnd, next := lineBounds(pos)
		if len(line) > 0 {
			nf := 1 + bytes.Count(line, delimBytes)
			rec := all[off : off+nf : off+nf]
			fieldStart := pos
			for i := 0; i < nf; i++ {
				fieldEnd := lineEnd
				if i < nf-1 {
					fieldEnd = fieldStart + bytes.IndexByte(data[fieldStart:lineEnd], delim)
				}
				rec[i] = text[trimLeadingSpace(data, fieldStart, fieldEnd):fieldEnd]
				fieldStart = fieldEnd + 1
			}
			off += nf
			rows = append(rows, rec)
		}
		pos = next
	}
	return rows, true
}

func trimLeadingSpace(data []byte, start, end int) int {
	i := start
	for i < end {
		switch b := data[i]; {
		case b == ' ' || b == '\t' || b == '\r' || b == '\v' || b == '\f':
			i++
		case b >= 0x80:
			r, size := utf8.DecodeRune(data[i:end])
			if size > 0 && unicode.IsSpace(r) {
				i += size
			} else {
				return i
			}
		default:
			return i
		}
	}
	return i
}
