package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addUniqueLabelToPackagingTiers(ctx context.Context) error {
	const duplicate = `exists (
		select 1 from packaging_tiers kept
		where kept.product_id = packaging_tiers.product_id
			and kept.label = packaging_tiers.label
			and (kept.sort_order < packaging_tiers.sort_order
				or (kept.sort_order = packaging_tiers.sort_order and kept.id < packaging_tiers.id))
	)`
	if _, err := db.Exec(ctx, `delete from price_list_items where packaging_tier_id in (
		select id from packaging_tiers where `+duplicate+`)`); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `delete from packaging_tiers where `+duplicate); err != nil {
		return err
	}
	return schema.Alter(ctx, "packaging_tiers", func(table *schema.Blueprint) {
		table.Unique("product_id", "label")
	})
}
