package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The beacon dedup check filters catalog_events by workspace, link,
// session, event type, and product. Without an index covering those
// columns it scans the link's whole event history on every beacon hit.
func addCatalogEventsDedupIndex(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.Index("workspace_id", "catalog_link_id", "session_hash", "event_type", "product_id")
	})
}
