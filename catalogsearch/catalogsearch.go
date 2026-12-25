// Package catalogsearch finds products the way people type them on a phone:
// any word order, no accents, singular or plural, half a SKU. The buyer
// catalog applies the same rules in the browser (resources/js/lib/search.ts),
// and testdata/examples.json holds both to them.
package catalogsearch

import (
	"context"
	"strings"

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

// Filter narrows a query over the workspace's products to those that match.
// SQLite cannot fold accents, so the match runs here over the few text columns
// of the catalog. A blank query filters nothing.
func Filter(ctx context.Context, products *model.Builder[models.Product], workspaceID int64, query string) (*model.Builder[models.Product], error) {
	words := terms(query)
	if len(words) == 0 {
		return products, nil
	}
	rows, err := db.Table("products").
		Select("products.id", "products.sku", "products.name", "products.description", "categories.name as category").
		LeftJoinOn("categories", func(q *db.Query) *db.Query {
			return q.WhereColumn("categories.id", "=", "products.category_id")
		}).
		WhereEq("products.workspace_id", workspaceID).Get[row](ctx)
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
