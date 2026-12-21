package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// referred_by_workspace_id is the workspace whose catalog signature brought
// a new account in, kept without a constraint so it outlives that workspace.
func addReferredByWorkspaceIDToWorkspacesTable(ctx context.Context) error {
	return schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.BigInteger("referred_by_workspace_id").Nullable()
	})
}
