package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The analytics page counts product_view events per product over a
// workspace's link set and occurred_at range. The dashboard index covers
// event_type and session_hash but not product_id, so every matching view
// fetched its table row just to read the product, and the tally sorted
// its matches in a temporary btree because product_id was not in index
// order. These indexes keep the tally index-only and grouped:
//
//   - (link, type, occurred_at, product): per-link view tallies for
//     narrow link sets stay index-only.
//   - (type, product, link, occurred_at): the full link set's view tally
//     arrives grouped by product with no temporary sort.
func addCatalogEventsAnalyticsIndexes(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.Index("workspace_id", "catalog_link_id", "event_type", "occurred_at", "product_id")
		table.Index("workspace_id", "event_type", "product_id", "catalog_link_id", "occurred_at")
	})
}
