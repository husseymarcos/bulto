package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCatalogEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "catalog_events", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.ForeignID("product_id").Nullable()
		table.Enum("event_type", "link_open", "product_view", "quote_submit", "search")
		table.String("session_hash").Length(64)
		table.JSONB("metadata_json").Default("{}")
		table.Timestamp("occurred_at")

		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "product_id").References("products", "workspace_id", "id").CascadeOnDelete()

		table.Index("workspace_id", "occurred_at")
		table.Index("workspace_id", "catalog_link_id", "occurred_at")
		table.Index("workspace_id", "product_id", "event_type")
	})
}
