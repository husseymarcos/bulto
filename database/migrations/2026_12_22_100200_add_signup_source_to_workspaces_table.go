package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// signup_source is the app or campaign that sent a new account here, and
// signup_placement the spot in it that held the link: /?from=liquida&at=cierre.
func addSignupSourceToWorkspacesTable(ctx context.Context) error {
	return schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.String("signup_source").Nullable()
		table.String("signup_placement").Nullable()
	})
}
