package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Workspaces that already exist are past setup, so they are marked onboarded
// and their admins keep landing on the dashboard instead of the wizard.
func addOnboardedAtToWorkspacesTable(ctx context.Context) error {
	err := schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.Timestamp("onboarded_at").Nullable()
	})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "update workspaces set onboarded_at = created_at")
	return err
}
