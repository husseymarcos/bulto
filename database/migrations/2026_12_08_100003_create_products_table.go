package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createProductsTable(ctx context.Context) error {
	return schema.Create(ctx, "products", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("category_id").Nullable()
		table.String("sku")
		table.String("name")
		table.Text("description").Nullable()
		table.Enum("stock_status", "in_stock", "low_stock", "out_of_stock").Default("in_stock")
		table.Boolean("active").Default(true)
		table.Integer("sort_order").Default(0)
		table.Timestamps()

		table.Foreign("workspace_id", "category_id").References("categories", "workspace_id", "id").RestrictOnDelete()

		table.Unique("workspace_id", "sku")
		table.Unique("workspace_id", "id")
		table.Index("workspace_id", "category_id")
		table.Index("workspace_id", "active", "sort_order")
	})
}
