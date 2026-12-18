package catalogwrite

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// SetPrice stores one tier's price in one list, in minor units. A nil
// price clears the tier's price in the list (deleting its item, or
// doing nothing when there is none), which is how both the price
// editor's empty field and a price-less import read. Setting a
// non-nil price goes through the same writePrice rule
// Batch.applyRow uses per row.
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
		_, err := w.writePrice(ctx, priceListID, &item, tierID, *cents)
		return err
	}
	if !db.IsNotFound(err) {
		return err
	}
	if cents == nil {
		return nil
	}
	_, err = w.writePrice(ctx, priceListID, nil, tierID, *cents)
	return err
}

// writePrice sets cents on the tier's item in priceListID (creating it
// when existing is nil) and returns the stored row. An unchanged price
// writes nothing.
func (w Writer) writePrice(ctx context.Context, priceListID int64, existing *models.PriceListItem, tierID int64, cents int64) (models.PriceListItem, error) {
	if cents < 0 {
		return models.PriceListItem{}, ErrNegativePrice
	}
	if existing != nil {
		staged := *existing
		if cents != staged.UnitPriceCents {
			now := date.Now(ctx)
			if err := updateRow(ctx, "price_list_items", w.workspaceID, staged.ID, db.Values{
				"unit_price_cents": cents, "updated_at": now,
			}); err != nil {
				return models.PriceListItem{}, err
			}
			staged.UnitPriceCents, staged.UpdatedAt = cents, now
		}
		return staged, nil
	}
	now := date.Now(ctx)
	staged := models.PriceListItem{
		WorkspaceID: w.workspaceID, PriceListID: priceListID,
		PackagingTierID: tierID, UnitPriceCents: cents,
		CreatedAt: now, UpdatedAt: now,
	}
	id, err := db.Table("price_list_items").InsertGetID(ctx, db.Values{
		"workspace_id": staged.WorkspaceID, "price_list_id": staged.PriceListID,
		"packaging_tier_id": staged.PackagingTierID, "unit_price_cents": staged.UnitPriceCents,
		"created_at": now, "updated_at": now,
	})
	if err != nil {
		return models.PriceListItem{}, err
	}
	staged.ID = id
	return staged, nil
}
