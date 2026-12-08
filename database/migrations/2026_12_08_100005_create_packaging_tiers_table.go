package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPackagingTiersTable(ctx context.Context) error {
	return schema.Create(ctx, "packaging_tiers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("product_id")
		table.String("label")
		table.Integer("units_per_pack")
		table.Integer("min_packs").Default(1)
		table.Integer("sort_order").Default(0)
		table.Timestamps()

		table.Foreign("workspace_id", "product_id").References("products", "workspace_id", "id").CascadeOnDelete()
		table.Check("packaging_tiers_units_per_pack_positive", "units_per_pack > 0")
		table.Check("packaging_tiers_min_packs_positive", "min_packs > 0")

		table.Unique("workspace_id", "id")
		table.Index("workspace_id", "product_id", "sort_order")
	})
}
