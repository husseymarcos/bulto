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

// Register lists this workspace's price lists in name order, each with
// its priced-product and link counts.
func (s Service) Register(ctx context.Context) ([]Row, error) {
	// Count each relation before joining so multiple links never multiply tiers.
	productCounts := db.Table("price_list_items").
		Join("packaging_tiers", "packaging_tiers.id", "=", "price_list_items.packaging_tier_id").
		Select("price_list_items.price_list_id").
		SelectRaw("COUNT(DISTINCT packaging_tiers.product_id) AS total").
		WhereEq("price_list_items.workspace_id", s.workspaceID).
		WhereEq("packaging_tiers.workspace_id", s.workspaceID).
		GroupBy("price_list_items.price_list_id")
	linkCounts := db.Table("catalog_links").
		Select("price_list_id").
		SelectRaw("COUNT(*) AS total").
		WhereEq("workspace_id", s.workspaceID).
		GroupBy("price_list_id")

	return db.Table("price_lists").
		LeftJoinSub(productCounts, "products", "products.price_list_id", "=", "price_lists.id").
		LeftJoinSub(linkCounts, "links", "links.price_list_id", "=", "price_lists.id").
		WhereEq("price_lists.workspace_id", s.workspaceID).
		Select("id", "name", "currency", "show_prices", "is_default").
		SelectRaw("COALESCE(products.total, 0) AS priced_products, COALESCE(links.total, 0) AS links").
		OrderBy("name").OrderBy("id").
		Get[Row](ctx)
}
