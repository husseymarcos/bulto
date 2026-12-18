package pricelists

import (
	"context"

	"go.laravel.com/db"

	"app/models"
)

// Row is one price list in the register: the list plus how many
// products carry a price in it and how many links use it.
type Row struct {
	ID             int64           `json:"id"`
	Name           string          `json:"name"`
	Currency       models.Currency `json:"currency"`
	ShowPrices     bool            `json:"show_prices"`
	IsDefault      bool            `json:"is_default"`
	PricedProducts int             `json:"priced_products_count"`
	Links          int             `json:"links_count"`
}

// pricedProduct is one distinct (price list, product) pair with a price
// on any of the product's packaging tiers.
type pricedProduct struct {
	PriceListID int64 `db:"price_list_id"`
	ProductID   int64 `db:"product_id"`
}

// Register lists this workspace's price lists in name order, each with
// its priced-product and link counts. The counts are tallied in two
// grouped queries instead of one count per list; an empty workspace
// answers after the lists query alone.
func (s Service) Register(ctx context.Context) ([]Row, error) {
	lists, err := s.scoped().OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]Row, len(lists))
	index := make(map[int64]int, len(lists))
	for i, list := range lists {
		rows[i] = Row{
			ID: list.ID, Name: list.Name, Currency: list.Currency,
			ShowPrices: list.ShowPrices, IsDefault: list.IsDefault,
		}
		index[list.ID] = i
	}
	if len(lists) == 0 {
		return rows, nil
	}
	pairs, err := db.Table("price_list_items").
		Join("packaging_tiers", "packaging_tiers.id", "=", "price_list_items.packaging_tier_id").
		Select("price_list_items.price_list_id", "packaging_tiers.product_id").
		WhereEq("price_list_items.workspace_id", s.workspaceID).
		WhereEq("packaging_tiers.workspace_id", s.workspaceID).
		GroupBy("price_list_items.price_list_id", "packaging_tiers.product_id").
		Get[pricedProduct](ctx)
	if err != nil {
		return nil, err
	}
	for _, pair := range pairs {
		if i, ok := index[pair.PriceListID]; ok {
			rows[i].PricedProducts++
		}
	}
	links, err := db.Table("catalog_links").Select("price_list_id").
		WhereEq("workspace_id", s.workspaceID).Get[models.CatalogLink](ctx)
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		if i, ok := index[link.PriceListID]; ok {
			rows[i].Links++
		}
	}
	return rows, nil
}
