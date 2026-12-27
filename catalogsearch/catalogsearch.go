// Package catalogsearch finds products the way people type them on a phone:
// any word order, no accents, singular or plural, half a SKU. The buyer
// catalog applies the same rules in the browser (resources/js/lib/search.ts),
// and testdata/examples.json holds both to them.
package catalogsearch

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/models"
)

// MaxLength caps what a member may type.
const MaxLength = 100

// superscripts are the ones str.ASCII would drop: cable is sold by the mm².
var superscripts = strings.NewReplacer("²", "2", "³", "3")

func fold(text string) string { return strings.ToLower(str.ASCII(superscripts.Replace(text))) }

// terms are the words a product must contain, all of them. A final "s" is
// dropped so a plural finds the singular.
func terms(query string) []string {
	words := strings.Fields(fold(query))
	for i, word := range words {
		if len(word) > 3 {
			words[i] = strings.TrimSuffix(word, "s")
		}
	}
	return words
}

type row struct {
	ID          int64   `db:"id"`
	SKU         string  `db:"sku"`
	Name        string  `db:"name"`
	Description *string `db:"description"`
	Category    *string `db:"category"`
}

// foldClasses maps each char fold can output to the runes that fold to
// exactly that char, derived from fold itself so the table cannot drift from
// str.ASCII. specialPattern matches text holding a rune fold drops or
// expands to several chars (½, °, ß, unmapped scripts): a match may hide
// inside such a rune, so any text holding one stays a candidate and Go
// decides. Runes past the loop bound are absent from both and land in
// specialPattern, which keeps the prefilter a superset.
var foldClasses map[rune][]rune
var goodRunes []rune
var specialPattern string

func init() {
	foldClasses = map[rune][]rune{}
	add := func(r rune) {
		out := fold(string(r))
		if utf8.RuneCountInString(out) != 1 {
			return
		}
		o, _ := utf8.DecodeRuneInString(out)
		foldClasses[o] = append(foldClasses[o], r)
		if r >= 0x80 {
			goodRunes = append(goodRunes, r)
		}
	}
	for r := rune(0); r < 0x80; r++ {
		add(r)
	}
	for r := rune(0x80); r < 0x3000; r++ {
		add(r)
	}
	specialPattern = "*[^ -~" + string(goodRunes) + "]*"
}

// classPattern renders one GLOB character class for c: every rune folding
// to c. ']' leads and '-' trails so neither reads as syntax, and '^' never
// leads, where GLOB would negate the class.
func classPattern(c rune) (string, bool) {
	members := foldClasses[c]
	if len(members) == 0 {
		return "", false
	}
	if len(members) == 1 && members[0] == '^' {
		return "^", true
	}
	ordered := make([]rune, 0, len(members))
	if slices.Contains(members, ']') {
		ordered = append(ordered, ']')
	}
	for _, r := range members {
		if r != ']' && r != '-' {
			ordered = append(ordered, r)
		}
	}
	if slices.Contains(members, '-') {
		ordered = append(ordered, '-')
	}
	if ordered[0] == '^' {
		ordered[0], ordered[1] = ordered[1], ordered[0]
	}
	return "[" + string(ordered) + "]", true
}

// prefilterPattern is a GLOB matching any text whose fold could contain
// term: contiguous classes, since fold well-behaved runes keep their
// neighbours. ok is false for a char with no class, and Filter then scans
// every row as before.
func prefilterPattern(term string) (string, bool) {
	var sb strings.Builder
	sb.WriteByte('*')
	for _, c := range term {
		class, ok := classPattern(c)
		if !ok {
			return "", false
		}
		sb.WriteString(class)
	}
	sb.WriteByte('*')
	return sb.String(), true
}

func longest(words []string) string {
	best := words[0]
	for _, word := range words[1:] {
		if len(word) > len(best) {
			best = word
		}
	}
	return best
}

// Filter narrows a query over the workspace's products to those that match.
// SQLite cannot fold accents, so the match runs here over the few text
// columns of the catalog — but only over candidates a GLOB prefilter on the
// longest term lets through. Every term must appear in a match, and a term
// never spans the spaces between sku, name, category and description, so a
// match holds the term in one column's fold and the prefilter above (or the
// special-rune branch) always lets it through. A blank query filters
// nothing.
func Filter(ctx context.Context, products *model.Builder[models.Product], workspaceID int64, query string) (*model.Builder[models.Product], error) {
	words := terms(query)
	if len(words) == 0 {
		return products, nil
	}
	candidates := db.Table("products").
		Select("products.id", "products.sku", "products.name", "products.description", "categories.name as category").
		LeftJoinOn("categories", func(q *db.Query) *db.Query {
			return q.WhereColumn("categories.id", "=", "products.category_id")
		}).
		WhereEq("products.workspace_id", workspaceID)
	if pattern, ok := prefilterPattern(longest(words)); ok {
		columns := []string{"products.sku", "products.name", "products.description", "categories.name"}
		candidates = candidates.WhereGroup(func(q *db.Query) *db.Query {
			for i, column := range columns {
				if i == 0 {
					q = q.WhereRaw(column+" GLOB ?", pattern)
				} else {
					q = q.OrWhereRaw(column+" GLOB ?", pattern)
				}
				q = q.OrWhereRaw(column+" GLOB ?", specialPattern)
			}
			return q
		})
	}
	rows, err := candidates.Get[row](ctx)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, product := range rows {
		if product.matches(words) {
			ids = append(ids, product.ID)
		}
	}
	return products.WhereIn("id", ids), nil
}

func (r row) matches(words []string) bool {
	text := r.SKU + " " + r.Name
	if r.Category != nil {
		text += " " + *r.Category
	}
	if r.Description != nil {
		text += " " + *r.Description
	}
	text = fold(text)
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
