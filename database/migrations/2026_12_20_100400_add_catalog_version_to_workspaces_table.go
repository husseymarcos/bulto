package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// catalog_version is incremented whenever a workspace's buyer-visible
// catalog data (products, categories, tiers, prices, images, or share
// links) changes, so in-memory buyer catalog page caches across web and
// worker processes invalidate automatically without extra queries.
func addCatalogVersionToWorkspacesTable(ctx context.Context) error {
	return schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.BigInteger("catalog_version").Default(0)
	})
}
