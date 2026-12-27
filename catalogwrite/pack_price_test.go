package catalogwrite_test

import (
	"testing"

	"go.laravel.com/model"

	"app/catalogwrite"
	"app/models"
)

func TestChangingUnitsDropsTheClosedPackPrice(t *testing.T) {
	s := newWriteSetup(t)
	row := func(units int64, unit, pack *int64) catalogwrite.Row {
		return catalogwrite.Row{
			Patch:      catalogwrite.ProductPatch{SKU: "FOC-1", Name: "Foco"},
			Tier:       catalogwrite.TierInput{Label: "Pack", UnitsPerPack: units, MinPacks: 1},
			PriceCents: unit, PackPriceCents: pack,
		}
	}
	stored := func() models.PriceListItem {
		t.Helper()
		item, err := model.Query[models.PriceListItem]().Sole(s.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	if applied, errs := s.apply(t, row(60, nil, new(int64(100000)))); applied != 1 || len(errs) > 0 {
		t.Fatalf("applied %d, errors %v", applied, errs)
	}
	if item := stored(); item.UnitPriceCents != 1667 || item.PackPriceCents == nil || *item.PackPriceCents != 100000 {
		t.Fatalf("item = %+v, want the closed price beside a rounded unit price", item)
	}
	// Without a price the row only touches the product, so the closed price stays.
	s.apply(t, row(60, nil, nil))
	if item := stored(); item.PackPriceCents == nil {
		t.Fatal("a row without prices dropped the closed price")
	}
	// The same 1.000 for 100 units would be another deal: only the unit price survives.
	s.apply(t, row(100, nil, nil))
	if item := stored(); item.PackPriceCents != nil || item.UnitPriceCents != 1667 {
		t.Fatalf("item = %+v, want only the unit price after the pack grew", item)
	}
}

func TestResizingATierCreatedInTheSameWriteDropsItsClosedPrice(t *testing.T) {
	s := newWriteSetup(t)
	row := func(units int64, pack *int64) catalogwrite.Row {
		return catalogwrite.Row{
			Patch:          catalogwrite.ProductPatch{SKU: "FOC-1", Name: "Foco"},
			Tier:           catalogwrite.TierInput{Label: "Pack", UnitsPerPack: units, MinPacks: 1},
			PackPriceCents: pack,
		}
	}
	if applied, errs := s.apply(t, row(60, new(int64(100000))), row(12, nil)); applied != 2 || len(errs) > 0 {
		t.Fatalf("applied %d, errors %v", applied, errs)
	}
	item, err := model.Query[models.PriceListItem]().Sole(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if item.PackPriceCents != nil || item.UnitPriceCents != 1667 {
		t.Fatalf("item = %+v, want only the unit price: the closed one was for 60 units", item)
	}
}
