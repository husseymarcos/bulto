package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addHideMissingToCatalogImportsTable(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_imports", func(table *schema.Blueprint) {
		table.Boolean("hide_missing").Default(false)
	})
}
