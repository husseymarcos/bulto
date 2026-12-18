package catalogwrite_test

import (
	"errors"
	"testing"

	"go.laravel.com/model"

	"app/catalogwrite"
	pricing "app/internal/catalog"
	"app/models"
)

// ApplyRows owns per-row isolation: the bad first row (invalid tier,
// failing after the category and product steps) reports a RowError and
// writes nothing, while the good rows around it — including a later row
// for the same SKU and category — still land.
func TestBatchApplyRowsIsolatesBadRow(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	category := "Bazar"
	patch := catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"}
	row := func(label string, units, price int64) catalogwrite.Row {
		return catalogwrite.Row{
			Category:   &category,
			Patch:      patch,
			Tier:       catalogwrite.TierInput{Label: label, UnitsPerPack: units, MinPacks: 1},
			PriceCents: cents(price),
		}
	}

	batch, err := s.writes.NewBatch(ctx, s.list.ID, []string{category}, []string{"TAZA-12"})
	if err != nil {
		t.Fatal(err)
	}
	bad := row("Rota", 0, 100)
	applied, errs, err := batch.ApplyRows(ctx, []catalogwrite.Row{
		bad,
		row("Unidad", 1, 100),
		row("Caja x12", 12, 200),
		row("Unidad", 1, 300),
	})
	if err != nil {
		t.Fatal(err)
	}
	if applied != 3 {
		t.Fatalf("applied = %d, want 3", applied)
	}
	if len(errs) != 1 || errs[0].Index != 0 || errs[0].SKU != "TAZA-12" ||
		!errors.Is(errs[0].Err, pricing.ErrInvalidTier) {
		t.Fatalf("row errors = %+v, want only row 0 with ErrInvalidTier", errs)
	}
	if n, err := model.Query[models.Product]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 1 {
		t.Fatalf("products = %d, err %v, want 1 (bad row wrote none)", n, err)
	}
	if n, err := model.Query[models.Category]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 1 {
		t.Fatalf("categories = %d, err %v, want 1", n, err)
	}

	product, err := model.Query[models.Product]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("sku", "TAZA-12").Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tiers := s.tiers(t, product.ID)
	if len(tiers) != 2 {
		t.Fatalf("tiers = %+v, want 2 (bad row's tier rolled back)", tiers)
	}
	unidad, caja := tiers[0], tiers[1]
	if unidad.Label != "Unidad" || unidad.SortOrder != 0 {
		t.Fatalf("first tier = %+v, want Unidad at sort_order 0", unidad)
	}
	if caja.Label != "Caja x12" || caja.SortOrder != 1 {
		t.Fatalf("second tier = %+v, want Caja x12 at sort_order 1", caja)
	}
	if got := s.price(t, unidad.ID); got == nil || *got != 300 {
		t.Fatalf("price after re-applied row = %v, want 300", got)
	}
	if got := s.price(t, caja.ID); got == nil || *got != 200 {
		t.Fatalf("caja price = %v, want 200", got)
	}
}

// Re-applying an unchanged row must not rewrite the product, tier, or
// price row (their updated_at stays put, as with model.Update's dirty
// check), while a changed name or price still lands. Accent-variant
// category names keep resolving to the one cached category.
func TestBatchUnchangedRowWritesNothing(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	category := "Lámpara LED"
	patch := catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"}

	batch, err := s.writes.NewBatch(ctx, s.list.ID, []string{category}, []string{"TAZA-12"})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(cat string, p catalogwrite.ProductPatch, price int64) {
		t.Helper()
		applied, errs, err := batch.ApplyRows(ctx, []catalogwrite.Row{{
			Category:   &cat,
			Patch:      p,
			Tier:       catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
			PriceCents: cents(price),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if applied != 1 || len(errs) != 0 {
			t.Fatalf("applied = %d, errs = %+v, want 1 applied and no errors", applied, errs)
		}
	}
	stored := func() (models.Product, models.PackagingTier, models.PriceListItem) {
		t.Helper()
		product, err := model.Query[models.Product]().
			WhereEq("workspace_id", s.workspace.ID).WhereEq("sku", "TAZA-12").Sole(ctx)
		if err != nil {
			t.Fatal(err)
		}
		tier, err := model.Query[models.PackagingTier]().
			WhereEq("product_id", product.ID).Sole(ctx)
		if err != nil {
			t.Fatal(err)
		}
		item, err := model.Query[models.PriceListItem]().
			WhereEq("packaging_tier_id", tier.ID).Sole(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return product, tier, item
	}

	apply(category, patch, 100)
	beforeProduct, beforeTier, beforeItem := stored()

	// Identical row, accent-variant category: nothing is rewritten
	// and no second category appears.
	apply("Lampara LED", patch, 100)
	afterProduct, afterTier, afterItem := stored()
	if !afterProduct.UpdatedAt.Equal(beforeProduct.UpdatedAt) ||
		!afterTier.UpdatedAt.Equal(beforeTier.UpdatedAt) ||
		!afterItem.UpdatedAt.Equal(beforeItem.UpdatedAt) {
		t.Fatalf("unchanged row rewrote rows: product %v -> %v, tier %v -> %v, price %v -> %v",
			beforeProduct.UpdatedAt, afterProduct.UpdatedAt,
			beforeTier.UpdatedAt, afterTier.UpdatedAt,
			beforeItem.UpdatedAt, afterItem.UpdatedAt)
	}
	if n, err := model.Query[models.Category]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 1 {
		t.Fatalf("categories = %d, err %v, want 1", n, err)
	}

	// A changed name and price still land on the same rows.
	renamed := patch
	renamed.Name = "Taza grande"
	apply(category, renamed, 250)
	changedProduct, changedTier, changedItem := stored()
	if changedProduct.ID != beforeProduct.ID || changedProduct.Name != "Taza grande" ||
		changedTier.ID != beforeTier.ID || changedItem.ID != beforeItem.ID ||
		changedItem.UnitPriceCents != 250 {
		t.Fatalf("changed row = product %+v, tier %+v, price %+v, want same rows renamed and repriced",
			changedProduct, changedTier, changedItem)
	}
}

// A product can hold several tiers with one label (nothing prevents it
// in storage). Both writers must resolve that label to the same tier:
// the first by (sort_order, id) — not the first inserted, and not an
// arbitrary database row. Inserted out of order here so ID order and
// sort order disagree.
func TestDuplicateTierLabelMatchesFirstBySortOrder(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	product, err := s.writes.UpsertProduct(ctx, catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(units, sortOrder int64) models.PackagingTier {
		t.Helper()
		tier := models.PackagingTier{
			WorkspaceID: s.workspace.ID, ProductID: product.ID,
			Label: "Unidad", UnitsPerPack: units, MinPacks: 1, SortOrder: sortOrder,
		}
		if err := model.Create(ctx, &tier); err != nil {
			t.Fatal(err)
		}
		return tier
	}
	lastBySort := mk(10, 5) // smallest ID, largest sort_order
	winner := mk(20, 2)     // first by (sort_order, id)
	tieLoser := mk(30, 2)   // same sort_order as winner, larger ID
	if !(lastBySort.ID < winner.ID && winner.ID < tieLoser.ID) {
		t.Fatalf("fixture IDs = %d, %d, %d, want insertion order", lastBySort.ID, winner.ID, tieLoser.ID)
	}

	assert := func(wantWinnerUnits int64) {
		t.Helper()
		stored := s.tiers(t, product.ID) // ordered by (sort_order, id)
		if len(stored) != 3 {
			t.Fatalf("tiers = %+v, want the original 3 duplicates, no new tier", stored)
		}
		if stored[0].ID != winner.ID || stored[0].UnitsPerPack != wantWinnerUnits {
			t.Fatalf("winner tier = %+v, want ID %d with units %d", stored[0], winner.ID, wantWinnerUnits)
		}
		if stored[1].ID != tieLoser.ID || stored[1].UnitsPerPack != 30 {
			t.Fatalf("tie loser = %+v, want untouched units 30", stored[1])
		}
		if stored[2].ID != lastBySort.ID || stored[2].UnitsPerPack != 10 {
			t.Fatalf("late tier = %+v, want untouched units 10", stored[2])
		}
	}

	// Through the batch importer path.
	batch, err := s.writes.NewBatch(ctx, s.list.ID, nil, []string{"TAZA-12"})
	if err != nil {
		t.Fatal(err)
	}
	applied, errs, err := batch.ApplyRows(ctx, []catalogwrite.Row{{
		Patch:      catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"},
		Tier:       catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 99, MinPacks: 1},
		PriceCents: cents(500),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if applied != 1 || len(errs) != 0 {
		t.Fatalf("applied = %d, errs = %+v, want the row applied", applied, errs)
	}
	assert(99)
	if got := s.price(t, winner.ID); got == nil || *got != 500 {
		t.Fatalf("winner price = %v, want 500 on the matched tier", got)
	}
	if got := s.price(t, tieLoser.ID); got != nil {
		t.Fatalf("tie loser price = %v, want none", *got)
	}

	// Through the single-row writer: same tier, same rule.
	got, err := s.writes.UpsertTier(ctx, product, catalogwrite.TierInput{
		Label: "Unidad", UnitsPerPack: 55, MinPacks: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != winner.ID {
		t.Fatalf("UpsertTier matched tier %d, want winner %d", got.ID, winner.ID)
	}
	assert(55)
}
