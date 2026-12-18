package buyervisit

import (
	"context"

	"go.laravel.com/db"

	"app/models"
	"app/offers"
)

// Page is everything the catalog page renders for one visit. When the
// buyer is locked out, Page carries no products or categories at all —
// the page shows only the unlock prompt, and no product or price
// reaches it. CoverImage is the page's social image: the first
// offered product's thumbnail, "" when no offered product has one
// (callers fall back to the workspace logo, then the default image).
type Page struct {
	Locked     bool
	Products   []offers.Product
	Categories []Category
	CoverImage string
}

// Category is one buyer-facing filter: only categories that have a
// product on this link, so buyers never see empty filters.
type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Page loads the visit's page data in link order. A locked visit
// loads nothing.
func (v Visit) Page(ctx context.Context) (Page, error) {
	if v.Locked() {
		return Page{Locked: true}, nil
	}
	products, err := v.Offer.Products(ctx)
	if err != nil {
		return Page{}, err
	}
	categories, err := v.categories(ctx, products)
	if err != nil {
		return Page{}, err
	}
	cover := ""
	for _, product := range products {
		if product.ThumbURL != nil {
			cover = *product.ThumbURL
			break
		}
	}
	return Page{Products: products, Categories: categories, CoverImage: cover}, nil
}

// categories lists the categories of the link's offered products, in
// sort order. It issues no query when no product carries a category.
func (v Visit) categories(ctx context.Context, products []offers.Product) ([]Category, error) {
	seen := map[int64]bool{}
	ids := []int64{}
	for _, product := range products {
		if product.CategoryID != nil && !seen[*product.CategoryID] {
			seen[*product.CategoryID] = true
			ids = append(ids, *product.CategoryID)
		}
	}
	if len(ids) == 0 {
		return []Category{}, nil
	}
	rows, err := db.Table("categories").Select("id", "name").
		WhereEq("workspace_id", v.Link.WorkspaceID).
		WhereIn("id", ids).OrderBy("sort_order").OrderBy("name").OrderBy("id").
		Get[models.Category](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Category, 0, len(rows))
	for _, row := range rows {
		out = append(out, Category{ID: row.ID, Name: row.Name})
	}
	return out, nil
}
