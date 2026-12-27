package catalogwrite

import (
	"context"

	"go.laravel.com/db"

	"app/models"
)

// dropPackPrices turns the closed pack prices of tiers whose pack size changed
// back into unit prices, in every list. The amount was agreed for the old pack;
// the unit price beside it still holds for the new one.
func dropPackPrices(ctx context.Context, workspaceID int64, tierIDs []int64) error {
	if len(tierIDs) == 0 {
		return nil
	}
	_, err := scoped[models.PriceListItem](workspaceID).WhereIn("packaging_tier_id", tierIDs).
		WhereNotNull("pack_price_cents").Update(ctx, db.Values{"pack_price_cents": nil})
	return err
}
