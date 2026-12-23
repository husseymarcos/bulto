package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The products the wholesaler saw as missing from the file and chose to hide.
func addHideProductIDsToCatalogImportsTable(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_imports", func(table *schema.Blueprint) {
		table.JSON("hide_product_ids_json").Nullable()
	})
}
