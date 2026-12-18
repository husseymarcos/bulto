package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The admin product list (and the price-list prices page) read one
// workspace's products ORDER BY name, id with LIMIT/OFFSET pagination.
// Without this index SQLite must collect every product in the workspace
// and sort it before the first page — and again, skipping more rows,
// for every deeper page. The index serves the filter and the ordering
// in one walk, so a page costs the same at any depth.
func addProductsWorkspaceNameIndex(ctx context.Context) error {
	return schema.Alter(ctx, "products", func(table *schema.Blueprint) {
		table.Index("workspace_id", "name", "id")
	})
}
