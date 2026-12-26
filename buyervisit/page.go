package buyervisit

import (
	"context"
	"sort"

	"app/offers"
)

// Page is everything the catalog page renders for one visit. When the
// buyer is locked out, Page carries no products or categories at all.
// CoverImage is the first offered product's thumbnail, "" when no
// offered product has one.
type Page struct {
	Locked     bool
	Products   []offers.Product
	Categories []Category
	CoverImage string
}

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
	cover := ""
	for _, product := range products {
		if product.ThumbURL != nil {
			cover = *product.ThumbURL
			break
		}
	}
	return Page{Products: products, Categories: pageCategories(products), CoverImage: cover}, nil
}

// pageCategories lists the offered products' categories in category
// order (the catalogwrite.CategoryOrder rule: spreadsheet-placed first,
// unplaced (sort_order 0) last, then sort_order, name, id), taken from
// the category columns the product scan already joined. Products whose
// category is missing or in another workspace have no joined name and
// contribute nothing, as the old workspace-filtered lookup excluded them.
func pageCategories(products []offers.Product) []Category {
	type placed struct {
		Category
		sortOrder int64
	}
	seen := map[int64]bool{}
	placedCats := []placed{}
	for _, product := range products {
		if product.CategoryID == nil || product.CategoryName == nil {
			continue
		}
		id := *product.CategoryID
		if seen[id] {
			continue
		}
		seen[id] = true
		placedCats = append(placedCats, placed{Category{ID: id, Name: *product.CategoryName}, product.CategorySortOrder})
	}
	sort.Slice(placedCats, func(i, j int) bool {
		a, b := placedCats[i], placedCats[j]
		if az, bz := a.sortOrder == 0, b.sortOrder == 0; az != bz {
			return bz
		}
		if a.sortOrder != b.sortOrder {
			return a.sortOrder < b.sortOrder
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	out := make([]Category, len(placedCats))
	for i, c := range placedCats {
		out[i] = c.Category
	}
	return out
}
