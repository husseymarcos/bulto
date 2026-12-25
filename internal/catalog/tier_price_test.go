package catalog

import "testing"

func perUnit(cents map[int64]int64) map[int64]TierPrice {
	prices := make(map[int64]TierPrice, len(cents))
	for id, unit := range cents {
		prices[id] = PerUnit(unit)
	}
	return prices
}

func TestTierPrice(t *testing.T) {
	closed := PerPack(100000, 60)
	if closed.UnitCents != 1667 || closed.PackCents == nil || *closed.PackCents != 100000 {
		t.Fatalf("PerPack(100000, 60) = %+v, want 1667 per unit beside the closed price", closed)
	}
	if half := PerPack(5, 2); half.UnitCents != 3 {
		t.Fatalf("PerPack(5, 2) rounds to %d per unit, want 3", half.UnitCents)
	}
	if got := closed.Resized(); !got.Equal(PerUnit(1667)) {
		t.Fatalf("Resized() = %+v, want only the unit price", got)
	}
	if one := PerPack(2000, 1); !one.Equal(PerUnit(2000)) {
		t.Fatalf("PerPack of one unit = %+v, want a plain unit price", one)
	}
	if !closed.Equal(PerPack(100000, 60)) || closed.Equal(PerUnit(1667)) || PerUnit(1667).Equal(closed) {
		t.Fatal("Equal must compare both amounts by value")
	}
}
