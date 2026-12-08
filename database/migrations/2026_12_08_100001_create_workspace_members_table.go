package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWorkspaceMembersTable(ctx context.Context) error {
	return schema.Create(ctx, "workspace_members", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Enum("role", "admin", "rep")
		table.String("whatsapp_number").Nullable()
		table.Boolean("active").Default(true)
		table.Timestamps()

		table.Unique("workspace_id", "user_id")
		table.Unique("workspace_id", "id")
		table.Index("user_id")
	})
}
