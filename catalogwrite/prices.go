package catalogwrite

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// SetPrice stores one tier's price in one list, in minor units. A nil
// price clears the tier's price in the list (deleting its item, or
// doing nothing when there is none), which is how both the price
// editor's empty field and a price-less import read.
func (w Writer) SetPrice(ctx context.Context, priceListID, tierID int64, cents *int64) error {
	if cents != nil && *cents < 0 {
		return ErrNegativePrice
	}
	if _, err := scoped[models.PriceList](w.workspaceID).WhereEq("id", priceListID).First(ctx); err != nil {
		if db.IsNotFound(err) {
			return ErrPriceListNotFound
		}
		return err
	}
	if _, err := scoped[models.PackagingTier](w.workspaceID).WhereEq("id", tierID).First(ctx); err != nil {
		if db.IsNotFound(err) {
			return ErrTierNotFound
		}
		return err
	}
	item, err := scoped[models.PriceListItem](w.workspaceID).
		WhereEq("price_list_id", priceListID).WhereEq("packaging_tier_id", tierID).First(ctx)
	if err == nil {
		if cents == nil {
			return model.Delete(ctx, &item)
		}
		return model.Update(ctx, &item, db.Values{"unit_price_cents": *cents})
	}
	if !db.IsNotFound(err) {
		return err
	}
	if cents == nil {
		return nil
	}
	item = models.PriceListItem{
		WorkspaceID: w.workspaceID, PriceListID: priceListID,
		PackagingTierID: tierID, UnitPriceCents: *cents,
	}
	return model.Create(ctx, &item)
}
