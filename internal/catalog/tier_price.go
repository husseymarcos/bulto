package catalog

// TierPrice is what a tier costs in one price list, in cents: per unit, and
// for the whole pack when that price is closed. PackCents is then what a pack
// costs, and UnitCents only its rounded share. Build one with PerUnit or
// PerPack; a TierPrice never changes in place.
type TierPrice struct {
	UnitCents int64
	PackCents *int64
}

// PerUnit prices a tier by the unit: a pack costs its units.
func PerUnit(cents int64) TierPrice { return TierPrice{UnitCents: cents} }

// PerPack closes the price of a whole pack. The closed price of a pack of one
// is just its unit price.
func PerPack(cents, unitsPerPack int64) TierPrice {
	if unitsPerPack <= 1 {
		return PerUnit(cents)
	}
	// Rounded to the nearest cent, halves up.
	unit, rest := cents/unitsPerPack, cents%unitsPerPack
	if rest >= unitsPerPack-rest {
		unit++
	}
	return TierPrice{UnitCents: unit, PackCents: &cents}
}

// Resized is the price once its pack holds another number of units: a closed
// price was agreed for the old pack, so only the unit price is left.
func (p TierPrice) Resized() TierPrice { return PerUnit(p.UnitCents) }

func (p TierPrice) Equal(q TierPrice) bool {
	if p.UnitCents != q.UnitCents || p.PackCents == nil || q.PackCents == nil {
		return p.UnitCents == q.UnitCents && p.PackCents == q.PackCents
	}
	return *p.PackCents == *q.PackCents
}
