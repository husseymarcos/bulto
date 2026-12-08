package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCatalogImportsTable(ctx context.Context) error {
	return schema.Create(ctx, "catalog_imports", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("price_list_id")
		table.ForeignID("imported_by_member_id")
		table.String("filename")
		table.String("storage_path")
		table.Enum("status", "queued", "running", "completed", "failed").Default("queued")
		table.BigInteger("total_rows").Default(0)
		table.BigInteger("imported_rows").Default(0)
		table.BigInteger("failed_rows").Default(0)
		table.JSONB("errors_json").Default("[]")
		table.Timestamps()

		table.Foreign("workspace_id", "price_list_id").References("price_lists", "workspace_id", "id").RestrictOnDelete()
		table.Foreign("workspace_id", "imported_by_member_id").References("workspace_members", "workspace_id", "id").RestrictOnDelete()

		table.Index("workspace_id", "created_at")
		table.Index("workspace_id", "price_list_id")
	})
}
