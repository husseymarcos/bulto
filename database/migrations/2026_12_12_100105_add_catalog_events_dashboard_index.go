package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The dashboard reads catalog_events by workspace, link set, and occurred_at
// range, then needs event_type (weekly buckets) and session_hash (distinct
// sessions) from every matching row. Covering those columns in the index
// keeps both reads index-only instead of fetching each event row.
func addCatalogEventsDashboardIndex(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.Index("workspace_id", "catalog_link_id", "occurred_at", "event_type", "session_hash")
	})
}
