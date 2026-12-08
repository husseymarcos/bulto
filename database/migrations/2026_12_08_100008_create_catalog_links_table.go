package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCatalogLinksTable(ctx context.Context) error {
	return schema.Create(ctx, "catalog_links", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("created_by_member_id")
		table.ForeignID("price_list_id")
		table.String("token").Length(64).Unique()
		table.String("title")
		table.String("client_label").Nullable()
		table.String("pin_hash").Nullable()
		table.Enum("scope", "full", "curated")
		table.Timestamp("expires_at").Nullable()
		table.Boolean("active").Default(true)
		table.Timestamps()

		table.Foreign("workspace_id", "created_by_member_id").References("workspace_members", "workspace_id", "id").RestrictOnDelete()
		table.Foreign("workspace_id", "price_list_id").References("price_lists", "workspace_id", "id").RestrictOnDelete()

		table.Unique("workspace_id", "id")
		table.Index("workspace_id", "created_by_member_id")
		table.Index("workspace_id", "price_list_id")
	})
}
