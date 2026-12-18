package catalogwrite_test

import (
	"errors"
	"testing"

	"go.laravel.com/model"

	"app/catalogwrite"
	pricing "app/internal/catalog"
	"app/models"
)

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

func TestTierLabelsAreUniquePerProduct(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	product, err := s.writes.UpsertProduct(ctx, catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"})
	if err != nil {
		t.Fatal(err)
	}
	tiers, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
		{Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	unidad, caja := tiers[0], tiers[1]

	_, err = s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: unidad.ID, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
		{Label: "Unidad", UnitsPerPack: 6, MinPacks: 1},
	})
	var tierErr *catalogwrite.Error
	if !errors.As(err, &tierErr) || tierErr.Index != 1 || !errors.Is(err, catalogwrite.ErrDuplicateTierLabel) {
		t.Fatalf("SetTiers with a repeated label err = %v, want ErrDuplicateTierLabel at index 1", err)
	}

	if _, err := s.writes.UpsertTier(ctx, product, catalogwrite.TierInput{
		ID: caja.ID, Label: "Unidad", UnitsPerPack: 12, MinPacks: 1,
	}); !errors.Is(err, catalogwrite.ErrDuplicateTierLabel) {
		t.Fatalf("UpsertTier onto a sibling's label err = %v, want ErrDuplicateTierLabel", err)
	}

	swapped, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: unidad.ID, Label: "Caja x12", UnitsPerPack: 1, MinPacks: 1},
		{ID: caja.ID, Label: "Unidad", UnitsPerPack: 12, MinPacks: 1},
	})
	if err != nil {
		t.Fatalf("SetTiers swapping two labels: %v", err)
	}
	if swapped[0].ID != unidad.ID || swapped[0].Label != "Caja x12" ||
		swapped[1].ID != caja.ID || swapped[1].Label != "Unidad" {
		t.Fatalf("swapped = %+v, want the two tiers to keep their IDs and trade labels", swapped)
	}

	renamed, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: unidad.ID, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
	})
	if err != nil {
		t.Fatalf("SetTiers renaming onto a deleted tier's label: %v", err)
	}
	stored := s.tiers(t, product.ID)
	if len(renamed) != 1 || len(stored) != 1 || stored[0].ID != unidad.ID || stored[0].Label != "Unidad" {
		t.Fatalf("stored = %+v, want only the kept tier, relabeled Unidad", stored)
	}
}
