package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPriceListItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "price_list_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("price_list_id")
		table.ForeignID("packaging_tier_id")
		table.BigInteger("unit_price_cents")
		table.Timestamps()

		table.Foreign("workspace_id", "price_list_id").References("price_lists", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "packaging_tier_id").References("packaging_tiers", "workspace_id", "id").CascadeOnDelete()
		table.Check("price_list_items_unit_price_cents_non_negative", "unit_price_cents >= 0")

		table.Unique("price_list_id", "packaging_tier_id")
		table.Index("workspace_id", "packaging_tier_id")
	})
}
