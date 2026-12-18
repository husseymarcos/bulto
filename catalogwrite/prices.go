package catalogwrite

import (
	"context"
	"errors"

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
	err := pricelists.New(w.workspaceID).SetPrice(ctx, priceListID, tierID, cents)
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
