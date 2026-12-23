package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createImportReviewsTable(ctx context.Context) error {
	return schema.Create(ctx, "import_reviews", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("price_list_id")
		table.ForeignID("uploaded_by_member_id")
		table.String("filename")
		table.String("storage_path")
		table.Timestamps()

		table.Foreign("workspace_id", "price_list_id").References("price_lists", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "uploaded_by_member_id").References("workspace_members", "workspace_id", "id").CascadeOnDelete()

		table.Index("workspace_id", "uploaded_by_member_id")
		table.Index("workspace_id", "price_list_id")
	})
}
