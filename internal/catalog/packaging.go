package catalog

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidTier  = errors.New("catalog: invalid packaging tier")
	ErrTierNotFound = errors.New("catalog: packaging tier not found")
	ErrBelowMOQ     = errors.New("catalog: quantity below minimum order")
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

// MinUnits is the tier's MOQ expressed in units.
func (t Tier) MinUnits() int64 { return t.UnitsPerPack * t.MinPacks }

// SnapUnits rounds a requested unit quantity up to whole packs, never below MinPacks.
// Zero or negative requests snap to the MOQ.
func (t Tier) SnapUnits(units int64) (packs int64, err error) {
	if err := t.Validate(); err != nil {
		return 0, err
	}
	packs = 0
	if units > 0 {
		packs = (units + t.UnitsPerPack - 1) / t.UnitsPerPack
	}
	return max(packs, t.MinPacks), nil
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

// ResolveTier finds a product's tier by ID.
func ResolveTier(tiers []Tier, id int64) (Tier, error) {
	for _, t := range tiers {
		if t.ID == id {
			return t, t.Validate()
		}
	}
	return Tier{}, fmt.Errorf("%w: id %d", ErrTierNotFound, id)
}
