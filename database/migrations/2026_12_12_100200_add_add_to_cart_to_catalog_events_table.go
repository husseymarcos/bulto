package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The analytics funnel counts how many viewed products buyers add to
// their cart before ordering, so catalog_events gains the add_to_cart
// beacon type alongside the original four event types.
func addAddToCartToCatalogEventsTable(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.Enum("event_type", "link_open", "product_view", "quote_submit", "search", "add_to_cart").Change()
	})
}
