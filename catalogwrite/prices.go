package catalogwrite

import (
	"errors"

	"app/pricelists"
)

func validatePrice(cents int64) error {
	err := pricelists.ValidateCents(cents)
	switch {
	case errors.Is(err, pricelists.ErrNegativePrice):
		return ErrNegativePrice
	case errors.Is(err, pricelists.ErrPriceTooLarge):
		return ErrPriceTooLarge
	}
	return err
}
