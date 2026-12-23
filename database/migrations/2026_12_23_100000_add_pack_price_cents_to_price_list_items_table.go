package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The closed price of a whole pack. Without it, US$ 1.000 for a case of 12 was
// stored as US$ 83,33 each and came back as US$ 999,96.
func addPackPriceCentsToPriceListItemsTable(ctx context.Context) error {
	return schema.Alter(ctx, "price_list_items", func(table *schema.Blueprint) {
		table.BigInteger("pack_price_cents").Nullable()
	})
}
