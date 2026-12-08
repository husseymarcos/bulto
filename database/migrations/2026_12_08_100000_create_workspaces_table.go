package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWorkspacesTable(ctx context.Context) error {
	return schema.Create(ctx, "workspaces", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("slug").Unique()
		table.Enum("default_currency", "USD", "ARS").Default("ARS")
		table.String("whatsapp_default").Nullable()
		table.String("logo_path").Nullable()
		table.String("brand_color").Length(16).Nullable()
		table.Timestamps()
	})
}
