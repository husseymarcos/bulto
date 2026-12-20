package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The admin links list paginates one workspace's links (for admins) or one
// member's links (for reps) with ORDER BY created_at DESC, id DESC LIMIT 31.
// Without these indexes SQLite scans every visible link and builds a temp
// B-tree to sort them on every page. Both indexes serve the filter and the
// newest-first ordering in a single reverse index walk.
func addCatalogLinksListingIndexes(ctx context.Context) error {
	return schema.Alter(ctx, "catalog_links", func(table *schema.Blueprint) {
		table.Index("workspace_id", "created_at", "id")
		table.Index("workspace_id", "created_by_member_id", "created_at", "id")
	})
}
