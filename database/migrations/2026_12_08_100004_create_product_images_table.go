package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createProductImagesTable(ctx context.Context) error {
	return schema.Create(ctx, "product_images", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("product_id")
		table.String("storage_path")
		table.String("thumb_path").Nullable()
		table.Integer("sort_order").Default(0)
		table.Timestamps()

		table.Foreign("workspace_id", "product_id").References("products", "workspace_id", "id").CascadeOnDelete()

		table.Index("workspace_id", "product_id", "sort_order")
	})
}
