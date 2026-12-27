package clients

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/str"
)

// Order is how the clients page sorts its rows. Recent is the order List
// returns (most recent order first); the other two are the page's select.
type Order string

const (
	OrderRecent   Order = "recent"
	OrderQuiet    Order = "quiet"
	OrderFrequent Order = "frequent"
)

// Orders is every accepted order value, for request validation.
var Orders = []Order{OrderRecent, OrderQuiet, OrderFrequent}

// SearchClients narrows and orders a List result the way the clients page
// used to, in the browser: keep the clients whose normalized name contains
// the normalized query — or, when the query is phone-shaped, whose phone
// digits contain the query's digits — then apply the order. Recent keeps
// List's order, quiet reverses it, and frequent sorts by orders descending
// with ties keeping List's order. Filtering and ordering run here, over the
// folded list, so paging the result ships exactly the clients the page
// rendered before, just no longer all of them.
func SearchClients(list []Client, query string, order Order) []Client {
	needle := normalizeSearch(strings.TrimSpace(query))
	filtered := list
	if needle != "" {
		digits := phoneQueryDigits(needle)
		filtered = make([]Client, 0, len(list))
		for _, client := range list {
			if strings.Contains(normalizeSearch(client.Name), needle) ||
				(digits != "" && strings.Contains(digitsOnly(client.PhoneDisplay), digits)) {
				filtered = append(filtered, client)
			}
		}
	}
	switch order {
	case OrderQuiet:
		filtered = slices.Clone(filtered)
		slices.Reverse(filtered)
	case OrderFrequent:
		filtered = slices.Clone(filtered)
		slices.SortStableFunc(filtered, func(a, b Client) int {
			return cmp.Compare(b.Orders, a.Orders)
		})
	}
	return filtered
}

// phoneQueryDigits returns the query's digits when it is phone-shaped
// (digits, spaces, and +()- only), else "".
func phoneQueryDigits(needle string) string {
	for _, r := range needle {
		if r >= '0' && r <= '9' || r == ' ' || r == '+' || r == '(' || r == ')' || r == '-' {
			continue
		}
		return ""
	}
	return digitsOnly(needle)
}

func digitsOnly(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// typedSymbols are what people type for the symbols a name is full of, as
// resources/js/lib/search.ts spells them before decomposing.
var typedSymbols = strings.NewReplacer(
	"×", "x",
	"÷", "/",
	"⁄", "/",
	"°", "deg",
	"″", "\"",
	"′", "'",
	"“", "\"",
	"”", "\"",
	"‘", "'",
	"’", "'",
	"‐", "-",
	"‑", "-",
	"‒", "-",
	"–", "-",
	"—", "-",
	"−", "-",
	"ß", "ss",
	"æ", "ae",
	"œ", "oe",
	"ø", "o",
	"đ", "d",
	"ł", "l",
)

// normalizeSearch mirrors normalize in resources/js/lib/search.ts: spell
// the typed symbols, decompose accents and compatibility forms, drop the
// marks, spell again, lowercase. Spaces and punctuation stay, so matching is
// a plain substring test over both sides folded the same way.
func normalizeSearch(text string) string {
	// ASCII text has no typed symbols and decomposes to itself, so the
	// full fold is just a lowercase.
	ascii := true
	for _, r := range text {
		if r > unicode.MaxASCII {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(text)
	}
	spelled := typedSymbols.Replace(strings.ToLower(text))
	var b strings.Builder
	b.Grow(len(spelled))
	for _, r := range spelled {
		if unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me) {
			continue
		}
		if r < utf8.RuneSelf {
			b.WriteRune(r)
			continue
		}
		if folded := str.ASCII(string(r)); folded != "" {
			b.WriteString(folded)
			continue
		}
		if r >= 0xff01 && r <= 0xff5e {
			b.WriteRune(r - 0xfee0)
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(typedSymbols.Replace(b.String()))
}
