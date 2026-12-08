package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCategoriesTable(ctx context.Context) error {
	return schema.Create(ctx, "categories", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("slug")
		table.Integer("sort_order").Default(0)
		table.Timestamps()

		table.Unique("workspace_id", "slug")
		table.Unique("workspace_id", "id")
		table.Index("workspace_id", "sort_order")
	})
}
