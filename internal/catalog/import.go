package catalog

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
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
	for _, prefix := range []string{"US$", "$"} {
		if strings.HasPrefix(strings.ToUpper(s), prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			break
		}
	}
	if s == "" {
		return 0, false, fmt.Errorf("price %q has no amount", text)
	}
	if strings.HasPrefix(s, "-") {
		return 0, false, fmt.Errorf("price %q must not be negative", text)
	}
	digits, frac, err := splitPrice(s)
	if err != nil {
		return 0, false, fmt.Errorf("price %q: %w", text, err)
	}
	if len(frac) == 1 {
		frac += "0"
	}
	total, err := strconv.ParseInt(digits+frac, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("price %q is out of range", text)
	}
	return total, true, nil
}

// splitPrice returns the integer digits (separators removed) and the fraction
// digits, both already validated.
func splitPrice(s string) (digits string, frac string, err error) {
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
	if decimal == 0 {
		if !allDigits(s) {
			return "", "", fmt.Errorf("not a number")
		}
		return s, "00", nil
	}
	intPart, tail := s[:strings.IndexByte(s, decimal)], s[strings.LastIndexByte(s, decimal)+1:]
	if strings.Contains(s, string(decimal)) && strings.Count(s, string(decimal)) > 1 {
		// Repeated decimal separator: every group must be a thousands group.
		groups := strings.Split(s, string(decimal))
		if !validGroups(groups) {
			return "", "", fmt.Errorf("invalid grouping")
		}
		return strings.Join(groups, ""), "00", nil
	}
	if intPart == "" || !allDigits(tail) {
		return "", "", fmt.Errorf("not a number")
	}
	// The other separator, when present, is a thousands separator in the
	// integer part. A lone separator with three trailing digits and a short
	// integer part is a thousands group, not three decimal places.
	intDigits := strings.ReplaceAll(intPart, string(otherSep(decimal)), "")
	if !allDigits(intDigits) || intDigits == "" {
		return "", "", fmt.Errorf("invalid grouping")
	}
	other := strings.Count(intPart, string(otherSep(decimal)))
	if other == 0 && len(tail) == 3 && len(intDigits) <= 3 {
		return intDigits + tail, "00", nil
	}
	if len(tail) > 2 {
		return "", "", fmt.Errorf("more than two decimal digits")
	}
	if other > 0 && !validGroups(strings.Split(intPart, string(otherSep(decimal)))) {
		return "", "", fmt.Errorf("invalid grouping")
	}
	return intDigits, tail, nil
}

func otherSep(decimal byte) byte {
	if decimal == '.' {
		return ','
	}
	return '.'
}

func validGroups(groups []string) bool {
	for i, g := range groups {
		if !allDigits(g) || g == "" {
			return false
		}
		if i == 0 {
			if len(g) > 3 {
				return false
			}
		} else if len(g) != 3 {
			return false
		}
	}
	return len(groups) > 1
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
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
	columns := map[string]int{}
	for i, cell := range all[headerAt] {
		key := strings.ToLower(strings.TrimSpace(cell))
		if field, ok := importColumns[key]; ok {
			if _, dup := columns[field]; !dup {
				columns[field] = i
			}
		}
	}
	for _, required := range []string{"sku", "name"} {
		if _, ok := columns[required]; !ok {
			return nil, nil, fmt.Errorf("missing required column %q", required)
		}
	}
	var rows []ImportRow
	var errs []RowError
	for i := headerAt + 1; i < len(all); i++ {
		cells := all[i]
		if !anyNonEmpty(cells) {
			continue
		}
		rowNumber := int64(i + 1)
		get := func(field string) string {
			idx, ok := columns[field]
			if !ok || idx >= len(cells) {
				return ""
			}
			return strings.TrimSpace(cells[idx])
		}
		parsed, rowErr := parseImportRow(get, rowNumber)
		if rowErr != nil {
			errs = append(errs, *rowErr)
			continue
		}
		rows = append(rows, parsed)
	}
	return rows, errs, nil
}

func parseImportRow(get func(string) string, rowNumber int64) (ImportRow, *RowError) {
	row := ImportRow{Row: rowNumber, SKU: get("sku"), Name: get("name"), TierLabel: get("tier_label"), UnitsPerPack: 1, MinPacks: 1}
	fail := func(message string) (ImportRow, *RowError) {
		return ImportRow{}, &RowError{Row: rowNumber, SKU: row.SKU, Message: message}
	}
	if row.SKU == "" {
		return fail("sku is required")
	}
	if row.Name == "" {
		return fail("name is required")
	}
	if v := get("description"); v != "" {
		row.Description = &v
	}
	if v := get("category"); v != "" {
		row.Category = &v
	}
	switch v := strings.ToLower(get("stock_status")); v {
	case "":
	case "in_stock", "low_stock", "out_of_stock":
		row.StockStatus = &v
	default:
		return fail(fmt.Sprintf("stock_status %q must be in_stock, low_stock or out_of_stock", v))
	}
	if v := get("active"); v != "" {
		b, err := parseActive(v)
		if err != nil {
			return fail(err.Error())
		}
		row.Active = &b
	}
	if row.TierLabel == "" {
		row.TierLabel = "Unidad"
	}
	var err error
	row.UnitsPerPack, err = parsePackCount(get("units_per_pack"), row.UnitsPerPack)
	if err != nil {
		return fail(err.Error())
	}
	row.MinPacks, err = parsePackCount(get("min_packs"), row.MinPacks)
	if err != nil {
		return fail(err.Error())
	}
	if cents, present, perr := ParsePriceText(get("price")); perr != nil {
		return fail(perr.Error())
	} else if present {
		row.PriceCents = &cents
	}
	return row, nil
}

func parseActive(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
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
		if strings.TrimSpace(c) != "" {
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
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	if first := firstLine(data); strings.Count(first, ";") > strings.Count(first, ",") {
		reader.Comma = ';'
	}
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("the file is empty")
	}
	return rows, nil
}

func firstLine(data []byte) string {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	return string(line)
}
