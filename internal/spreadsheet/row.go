package spreadsheet

import (
	"fmt"
	"strconv"
	"strings"

	"app/internal/catalog"
)

// cell is one spreadsheet cell. number marks a cell the spreadsheet stored
// as a number, whose text is a plain decimal with a '.' separator. Every
// other cell is text somebody typed, where "12.125" means twelve thousand.
type cell struct {
	text   string
	number bool
}

var columnNames = map[string]string{
	"sku": "sku", "name": "name", "nombre": "name",
	"description": "description", "descripcion": "description", "descripción": "description",
	"category": "category", "categoria": "category", "categoría": "category",
	"stock_status": "stock_status", "stock": "stock_status", "estado": "stock_status",
	"active": "active", "activo": "active",
	"tier_label": "tier_label", "tier": "tier_label", "presentacion": "tier_label", "presentación": "tier_label",
	"units_per_pack": "units_per_pack", "unidades_por_pack": "units_per_pack", "unidades": "units_per_pack",
	"min_packs": "min_packs", "packs_minimos": "min_packs", "minimos": "min_packs",
	"price": "price", "precio": "price", "unit_price": "price", "precio_unitario": "price",
	"pack_price": "pack_price", "precio_pack": "pack_price", "precio_por_pack": "pack_price",
	"precio_bulto": "pack_price", "precio_caja": "pack_price",
}

// columnsFor maps a header row to column indexes. A missing required
// column is fatal.
func columnsFor(header []cell) (columnIndex, error) {
	columns := columnIndex{
		sku: -1, name: -1, description: -1, category: -1, stockStatus: -1,
		active: -1, tierLabel: -1, unitsPerPack: -1, minPacks: -1, price: -1, packPrice: -1,
	}
	for i, c := range header {
		key := strings.ToLower(strings.TrimSpace(c.text))
		if field, ok := columnNames[key]; ok {
			columns.set(field, i)
		}
	}
	if columns.sku < 0 {
		return columns, &FileError{Message: `Falta la columna "sku".`}
	}
	if columns.name < 0 {
		return columns, &FileError{Message: `Falta la columna "nombre".`}
	}
	return columns, nil
}

// arenas backs every pointer field of the parsed rows with one
// allocation per value kind instead of one allocation per field. Slots are
// never mutated after being appended, so pointers taken from an arena stay
// valid and keep their value for the life of the returned rows.
type arenas struct {
	strs  []string
	bools []bool
	cents []int64
}

func newArenas(capacity int) arenas {
	return arenas{
		strs:  make([]string, 0, capacity*3),
		bools: make([]bool, 0, capacity),
		cents: make([]int64, 0, capacity),
	}
}

func (a *arenas) strPtr(v string) *string {
	a.strs = append(a.strs, v)
	return &a.strs[len(a.strs)-1]
}

func (a *arenas) boolPtr(v bool) *bool {
	a.bools = append(a.bools, v)
	return &a.bools[len(a.bools)-1]
}

func (a *arenas) centsPtr(v int64) *int64 {
	a.cents = append(a.cents, v)
	return &a.cents[len(a.cents)-1]
}

type columnIndex struct {
	sku, name, description, category, stockStatus int
	active, tierLabel, unitsPerPack, minPacks     int
	price, packPrice                              int
}

func (c *columnIndex) set(field string, idx int) {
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
	case "pack_price":
		if c.packPrice < 0 {
			c.packPrice = idx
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

func cellAt(cells []cell, idx int) string {
	if idx < 0 || idx >= len(cells) {
		return ""
	}
	return trimSpaceFast(cells[idx].text)
}

// parseRow applies the cell rules to one row. A non-empty message rejects it.
func parseRow(cells []cell, columns columnIndex, arenas *arenas, number int64) (Row, string) {
	row := Row{
		Row: number, SKU: cellAt(cells, columns.sku), Name: cellAt(cells, columns.name),
		TierLabel: cellAt(cells, columns.tierLabel), UnitsPerPack: 1, MinPacks: 1,
	}
	if row.SKU == "" {
		return Row{}, "falta el SKU."
	}
	if row.Name == "" {
		return Row{}, "falta el nombre."
	}
	if v := cellAt(cells, columns.description); v != "" {
		row.Description = arenas.strPtr(v)
	}
	if v := cellAt(cells, columns.category); v != "" {
		row.Category = arenas.strPtr(v)
	}
	if v := cellAt(cells, columns.stockStatus); v != "" {
		status, ok := matchStockStatus(v)
		if !ok {
			return Row{}, fmt.Sprintf("el stock %q no es válido. Usá in_stock, low_stock u out_of_stock.", v)
		}
		row.StockStatus = arenas.strPtr(status)
	}
	if v := cellAt(cells, columns.active); v != "" {
		active, ok := parseActive(v)
		if !ok {
			return Row{}, fmt.Sprintf("\"activo\" dice %q. Usá sí o no.", v)
		}
		row.Active = arenas.boolPtr(active)
	}
	if row.TierLabel == "" {
		row.TierLabel = "Unidad"
	}
	for _, count := range []struct {
		column int
		into   *int64
	}{{columns.unitsPerPack, &row.UnitsPerPack}, {columns.minPacks, &row.MinPacks}} {
		if v := cellAt(cells, count.column); v != "" {
			n, ok := parsePackCount(v)
			if !ok {
				return Row{}, fmt.Sprintf("%q no es una cantidad válida. Usá un número entero desde 1.", v)
			}
			*count.into = n
		}
	}
	// A closed pack price wins, so the unit price beside it is not even read.
	for _, price := range []struct {
		column int
		into   **int64
	}{{columns.packPrice, &row.PackPriceCents}, {columns.price, &row.PriceCents}} {
		cents, present, err := priceCell(cells, price.column)
		if err != nil {
			return Row{}, fmt.Sprintf("el precio %q no es válido. Usá, por ejemplo, 1.234,56.", cellAt(cells, price.column))
		}
		if present {
			*price.into = arenas.centsPtr(cents)
			break
		}
	}
	return row, ""
}

func priceCell(cells []cell, idx int) (cents int64, present bool, err error) {
	if idx < 0 || idx >= len(cells) {
		return 0, false, nil
	}
	if cells[idx].number {
		cents, err = catalog.ParsePriceNumber(cells[idx].text)
		return cents, err == nil, err
	}
	return catalog.ParsePriceText(cellAt(cells, idx))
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

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func parseActive(v string) (active, ok bool) {
	s := trimSpaceFast(v)
	if isASCII(s) {
		switch len(s) {
		case 1:
			if s == "1" {
				return true, true
			}
			if s == "0" {
				return false, true
			}
		case 2:
			if equalLowerASCII(s, "si") {
				return true, true
			}
			if equalLowerASCII(s, "no") {
				return false, true
			}
		case 3:
			if equalLowerASCII(s, "yes") {
				return true, true
			}
		case 4:
			if equalLowerASCII(s, "true") {
				return true, true
			}
		case 5:
			if equalLowerASCII(s, "false") {
				return false, true
			}
		}
		return false, false
	}
	switch strings.ToLower(s) {
	case "true", "1", "si", "sí", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	}
	return false, false
}

func parsePackCount(v string) (count int64, ok bool) {
	n, err := strconv.ParseInt(v, 10, 32)
	return n, err == nil && n >= 1
}

func anyNonEmpty(cells []cell) bool {
	for _, c := range cells {
		if hasNonSpace(c.text) {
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
