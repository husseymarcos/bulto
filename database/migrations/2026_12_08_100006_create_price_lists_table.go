package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createPriceListsTable(ctx context.Context) error {
	err := schema.Create(ctx, "price_lists", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Enum("currency", "USD", "ARS")
		table.Boolean("show_prices").Default(true)
		table.Boolean("is_default").Default(false)
		table.Timestamps()

		table.Unique("workspace_id", "id")
		table.Index("workspace_id")
	})
	if err != nil {
		return err
	}

	_, err = db.Exec(ctx, `create unique index price_lists_one_default_per_workspace on price_lists (workspace_id) where is_default`)
	return err
}
