package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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

// ParsePriceText converts a spreadsheet price to integer cents. It accepts
// LATAM ("1.234,56") and US ("1,234.56") grouping, an optional "$" or "US$"
// prefix, and plain integers ("850" means 850.00). A lone separator followed
// by exactly three digits reads as a thousands group ("1.234" is 1234), never
// as three decimal places; money never carries more than two decimal digits.
// Empty text returns present=false.
func ParsePriceText(text string) (cents int64, present bool, err error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, false, nil
	}
	if len(s) >= 3 && lowerASCII(s[0]) == 'u' && lowerASCII(s[1]) == 's' && s[2] == '$' {
		s = strings.TrimSpace(s[3:])
	} else if s[0] == '$' {
		s = strings.TrimSpace(s[1:])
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
	lastDot := strings.LastIndexByte(s, '.')
	lastComma := strings.LastIndexByte(s, ',')
	decimal := byte(0)
	switch {
	case lastDot >= 0 && lastComma >= 0:
		if lastDot > lastComma {
			decimal = '.'
		} else {
			decimal = ','
		}
	case lastComma >= 0:
		decimal = ','
	case lastDot >= 0:
		decimal = '.'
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
	sepCount := 0
	for i := 0; i < len(s); i++ {
		if s[i] == decimal {
			sepCount++
		}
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
	intPart := s[:strings.IndexByte(s, decimal)]
	tail := s[strings.LastIndexByte(s, decimal)+1:]
	if intPart == "" || !allDigits(tail) {
		return 0, errNotNumber
	}
	// The other separator, when present, is a thousands separator in the
	// integer part. A lone separator with three trailing digits and a short
	// integer part is a thousands group, not three decimal places.
	other := otherSep(decimal)
	otherCount := 0
	digitLen := 0
	for i := 0; i < len(intPart); i++ {
		c := intPart[i]
		if c == other {
			otherCount++
			continue
		}
		if c < '0' || c > '9' {
			return 0, errInvalidGrouping
		}
		acc.add(c)
		digitLen++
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
	if otherCount > 0 && !validGroupsSep(intPart, other) {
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
func ParseImportRows(all [][]string) ([]ImportRow, []RowError, error) {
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
	columns := importColumnIdx{
		sku: -1, name: -1, description: -1, category: -1, stockStatus: -1,
		active: -1, tierLabel: -1, unitsPerPack: -1, minPacks: -1, price: -1,
	}
	for i, cell := range all[headerAt] {
		key := strings.ToLower(strings.TrimSpace(cell))
		if field, ok := importColumns[key]; ok {
			columns.set(field, i)
		}
	}
	if columns.sku < 0 {
		return nil, nil, fmt.Errorf("missing required column %q", "sku")
	}
	if columns.name < 0 {
		return nil, nil, fmt.Errorf("missing required column %q", "name")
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

func cellAt(cells []string, idx int) string {
	if idx < 0 || idx >= len(cells) {
		return ""
	}
	return strings.TrimSpace(cells[idx])
}

func parseImportRow(cells []string, columns importColumnIdx, arenas *importArenas, rowNumber int64) (ImportRow, *RowError) {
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
	if cents, present, perr := ParsePriceText(cellAt(cells, columns.price)); perr != nil {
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
	switch {
	case equalLowerASCII(v, "in_stock"):
		return "in_stock", true
	case equalLowerASCII(v, "low_stock"):
		return "low_stock", true
	case equalLowerASCII(v, "out_of_stock"):
		return "out_of_stock", true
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
	s := strings.TrimSpace(v)
	if isASCII(s) {
		switch {
		case equalLowerASCII(s, "true"), s == "1", equalLowerASCII(s, "si"), equalLowerASCII(s, "yes"):
			return true, nil
		case equalLowerASCII(s, "false"), s == "0", equalLowerASCII(s, "no"):
			return false, nil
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

func anyNonEmpty(cells []string) bool {
	for _, c := range cells {
		if hasNonSpace(c) {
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
