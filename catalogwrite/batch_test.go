package catalogwrite_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/catalogwrite"
	pricing "app/internal/catalog"
	"app/models"
)

// A row rolled back by the caller's savepoint must not leak into the
// batch: the next row for the same SKU and category starts clean, and
// tier sort orders follow the one-row-at-a-time writer.
func TestBatchFailedRowDoesNotPoisonBatch(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	category := "Bazar"
	patch := catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza"}

	batch, err := s.writes.NewBatch(ctx, s.list.ID, []string{category}, []string{"TAZA-12"})
	if err != nil {
		t.Fatal(err)
	}

	// The tier is invalid, so the row fails after the category and
	// product steps; the caller's transaction rolls all of it back.
	rowErr := db.Transaction(ctx, func(tx context.Context) error {
		return batch.ApplyRow(tx, &category, patch, catalogwrite.TierInput{
			Label: "Rota", UnitsPerPack: 0, MinPacks: 1,
		}, cents(100))
	})
	if !errors.Is(rowErr, pricing.ErrInvalidTier) {
		t.Fatalf("invalid tier row err = %v, want ErrInvalidTier", rowErr)
	}
	if n, err := model.Query[models.Product]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 0 {
		t.Fatalf("products after rolled-back row = %d, err %v, want 0", n, err)
	}
	if n, err := model.Query[models.Category]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 0 {
		t.Fatalf("categories after rolled-back row = %d, err %v, want 0", n, err)
	}

	apply := func(label string, units, price int64) models.PackagingTier {
		t.Helper()
		var tier models.PackagingTier
		err := db.Transaction(ctx, func(tx context.Context) error {
			if err := batch.ApplyRow(tx, &category, patch, catalogwrite.TierInput{
				Label: label, UnitsPerPack: units, MinPacks: 1,
			}, &price); err != nil {
				return err
			}
			product, err := model.Query[models.Product]().
				WhereEq("workspace_id", s.workspace.ID).WhereEq("sku", "TAZA-12").Sole(tx)
			if err != nil {
				return err
			}
			tier, err = model.Query[models.PackagingTier]().
				WhereEq("product_id", product.ID).WhereEq("label", label).Sole(tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return tier
	}

	unidad := apply("Unidad", 1, 100)
	if unidad.SortOrder != 0 {
		t.Fatalf("first tier sort_order = %d, want 0", unidad.SortOrder)
	}
	caja := apply("Caja x12", 12, 200)
	if caja.SortOrder != 1 {
		t.Fatalf("second tier sort_order = %d, want 1", caja.SortOrder)
	}
	// Re-applying Unidad updates the same tier and its price.
	again := apply("Unidad", 1, 300)
	if again.ID != unidad.ID {
		t.Fatalf("re-applied tier ID = %d, want %d", again.ID, unidad.ID)
	}
	if got := s.price(t, unidad.ID); got == nil || *got != 300 {
		t.Fatalf("price after batch update = %v, want 300", got)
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
		err := db.Transaction(ctx, func(tx context.Context) error {
			return batch.ApplyRow(tx, &cat, p, catalogwrite.TierInput{
				Label: "Unidad", UnitsPerPack: 1, MinPacks: 1,
			}, &price)
		})
		if err != nil {
			t.Fatal(err)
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
