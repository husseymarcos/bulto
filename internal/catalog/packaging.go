package catalog

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidTier = errors.New("catalog: invalid packaging tier")
	ErrBelowMOQ    = errors.New("catalog: quantity below minimum order")
)

// Tier is one way a product is sold, e.g. "Unidad" (1), "Caja x12" (12), "Bulto x48" (48).
type Tier struct {
	ID           int64
	Label        string
	UnitsPerPack int64
	MinPacks     int64
}

func (t Tier) Validate() error {
	if t.UnitsPerPack < 1 {
		return fmt.Errorf("%w %q: units per pack must be at least 1", ErrInvalidTier, t.Label)
	}
	if t.MinPacks < 1 {
		return fmt.Errorf("%w %q: min packs must be at least 1", ErrInvalidTier, t.Label)
	}
	return nil
}

// CheckPacks rejects pack counts below the tier's minimum instead of silently raising them.
func (t Tier) CheckPacks(packs int64) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if packs < t.MinPacks {
		return fmt.Errorf("%w: %q requires at least %d, got %d", ErrBelowMOQ, t.Label, t.MinPacks, packs)
	}
	return nil
}
