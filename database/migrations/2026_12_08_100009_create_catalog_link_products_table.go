package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCatalogLinkProductsTable(ctx context.Context) error {
	return schema.Create(ctx, "catalog_link_products", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.ForeignID("product_id")
		table.Integer("sort_order").Default(0)

		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "product_id").References("products", "workspace_id", "id").CascadeOnDelete()

		table.Unique("catalog_link_id", "product_id")
		table.Index("workspace_id", "product_id")
	})
}
