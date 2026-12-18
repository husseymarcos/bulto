package catalogwrite

import (
	"context"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/pricelists"
)

// SetPrice stores one tier's price in one list, in minor units. A nil
// price clears the tier's price in the list (deleting its item, or
// doing nothing when there is none), which is how both the price
// editor's empty field and a price-less import read. The price-list
// module owns the write (including the shared maximum); this wrapper
// only translates its rule failures onto this package's sentinels so
// existing callers keep matching the errors they already handle.
func (w Writer) SetPrice(ctx context.Context, priceListID, tierID int64, cents *int64) error {
	return priceError(pricelists.New(w.workspaceID).SetPrice(ctx, priceListID, tierID, cents))
}

func priceError(err error) error {
	switch {
	case errors.Is(err, pricelists.ErrNegativePrice):
		return ErrNegativePrice
	case errors.Is(err, pricelists.ErrPriceTooLarge):
		return ErrPriceTooLarge
	case errors.Is(err, pricelists.ErrListNotFound):
		return ErrPriceListNotFound
	case errors.Is(err, pricelists.ErrTierNotFound):
		return ErrTierNotFound
	}
	return err
}

// writePrice is Batch.applyRow's per-row price write: it sets cents on
// the tier's item in priceListID (creating it when existing is nil) and
// returns the stored row, under the same limits SetPrice enforces
// (pricelists.ValidateCents). An unchanged price writes nothing.
func (w Writer) writePrice(ctx context.Context, priceListID int64, existing *models.PriceListItem, tierID int64, cents int64) (models.PriceListItem, error) {
	if err := pricelists.ValidateCents(cents); err != nil {
		return models.PriceListItem{}, priceError(err)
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
