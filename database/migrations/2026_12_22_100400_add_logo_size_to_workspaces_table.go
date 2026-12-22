package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The size of the image at logo_path, so pages reserve its space before it
// loads.
func addLogoSizeToWorkspacesTable(ctx context.Context) error {
	return schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.Integer("logo_width").Nullable()
		table.Integer("logo_height").Nullable()
	})
}
