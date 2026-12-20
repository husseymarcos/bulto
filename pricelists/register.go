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

type listCount struct {
	PriceListID int64 `db:"price_list_id"`
	Total       int   `db:"total"`
}

// Register lists this workspace's price lists in name order, each with
// its priced-product and link counts.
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
	productCounts, err := db.Table("price_list_items").
		Join("packaging_tiers", "packaging_tiers.id", "=", "price_list_items.packaging_tier_id").
		Select("price_list_items.price_list_id").
		SelectRaw("COUNT(DISTINCT packaging_tiers.product_id) AS total").
		WhereEq("price_list_items.workspace_id", s.workspaceID).
		WhereEq("packaging_tiers.workspace_id", s.workspaceID).
		GroupBy("price_list_items.price_list_id").
		Get[listCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, count := range productCounts {
		if i, ok := index[count.PriceListID]; ok {
			rows[i].PricedProducts = count.Total
		}
	}
	linkCounts, err := db.Table("catalog_links").
		Select("price_list_id").
		SelectRaw("COUNT(*) AS total").
		WhereEq("workspace_id", s.workspaceID).
		GroupBy("price_list_id").
		Get[listCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, count := range linkCounts {
		if i, ok := index[count.PriceListID]; ok {
			rows[i].Links = count.Total
		}
	}
	return rows, nil
}
