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
