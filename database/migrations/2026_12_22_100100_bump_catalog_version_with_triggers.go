package migrations

import (
	"context"
	"fmt"

	"go.laravel.com/db"
)

// bumpCatalogVersionWithTriggers makes the database advance
// workspaces.catalog_version, the key of the buyer page cache, on every
// change to a row a buyer's catalog is built from. See
// docs/adr/0001-catalog-version-lives-in-triggers.md.
//
// SQLite drops a table's triggers with the table, so a later migration
// that rebuilds one of these tables must create them again.
func bumpCatalogVersionWithTriggers(ctx context.Context) error {
	tables := []string{
		"categories", "products", "product_images", "packaging_tiers",
		"price_lists", "price_list_items", "catalog_links", "catalog_link_products",
	}
	operations := []struct{ name, event, row string }{
		{"ai", "INSERT", "NEW"},
		{"au", "UPDATE", "NEW"},
		{"ad", "DELETE", "OLD"},
	}
	for _, table := range tables {
		for _, op := range operations {
			if _, err := db.Exec(ctx, fmt.Sprintf(
				`CREATE TRIGGER %s_%s_catalog_version
				 AFTER %s ON %s
				 BEGIN
				     UPDATE workspaces SET catalog_version = catalog_version + 1 WHERE id = %s.workspace_id;
				 END`, table, op.name, op.event, table, op.row)); err != nil {
				return err
			}
		}
	}
	return nil
}
