package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Recent activity filters catalog_events by workspace, occurred_at range,
// link set, and event type, then orders by occurred_at DESC, id DESC LIMIT 20.
// Placing id immediately after occurred_at preserves exact ORDER BY order
// (avoiding a temp B-tree) while keeping catalog_link_id and event_type in
// the index so non-matching events are filtered without table lookups.
func addCatalogEventsOccurredAtIndex(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.Index("workspace_id", "occurred_at", "id", "catalog_link_id", "event_type")
	})
}
