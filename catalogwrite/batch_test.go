package catalogwrite_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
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
			PriceCents: new(price),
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
			PriceCents: new(price),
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
	product := s.taza(t)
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

// A mixed batch: every row-level failure kind interleaved with creates,
// in-batch duplicate SKUs, updates of preloaded rows, and accent-variant
// categories. Rejected rows stage nothing (no category, product, tier, or
// price leaks), successful rows land in order, and a category the preload missed is reused rather
// than duplicated.
func TestBatchApplyRowsMixedValidAndInvalidRows(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	strptr := func(v string) *string { return &v }

	category := func(name string) models.Category {
		t.Helper()
		c, err := s.writes.SaveCategory(ctx, models.Category{}, name, name)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	bazar, taller := category("Bazar"), category("Taller")
	seed := func(category *string, sku, name, label string, units, price int64) {
		t.Helper()
		if _, errs := s.apply(t, catalogwrite.Row{
			Category: category, Patch: catalogwrite.ProductPatch{SKU: sku, Name: name},
			Tier: catalogwrite.TierInput{Label: label, UnitsPerPack: units, MinPacks: 1}, PriceCents: new(price),
		}); len(errs) > 0 {
			t.Fatal(errs)
		}
	}
	seed(strptr("Bazar"), "EXIST-1", "Existente", "Unidad", 1, 500)
	seed(nil, "EXIST-1", "Existente", "Caja x12", 12, 1200)
	seed(nil, "OTHER-1", "Otra", "Unidad", 2, 900)
	exist, other := s.product(t, "EXIST-1"), s.product(t, "OTHER-1")
	existTiers := s.tiers(t, exist.ID)
	existTier, existCaja, otherTier := existTiers[0], existTiers[1], s.tiers(t, other.ID)[0]

	badStock := models.StockStatus("broken")
	// "Taller" is deliberately missing from the preload list: the batch
	// must find the stored category instead of inserting a duplicate.
	batch, err := s.writes.NewBatch(ctx, s.list.ID,
		[]string{"Bazar", "CocinaNueva", "Lámpara LED"},
		[]string{"EXIST-1", "OTHER-1", "NEW-1", "NEW-2", "NEW-3", "NEW-4"})
	if err != nil {
		t.Fatal(err)
	}
	rows := []catalogwrite.Row{
		// 0: unusable category name.
		{Category: strptr("!!!"), Patch: catalogwrite.ProductPatch{SKU: "BADCAT-1", Name: "Mala"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(10))},
		// 1: invalid stock status (its category spelling must not leak:
		// the stored name comes from row 7, the first successful row).
		{Category: strptr("COCINANUEVA"), Patch: catalogwrite.ProductPatch{SKU: "BADSTOCK-1", Name: "Mala", StockStatus: &badStock},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(10))},
		// 2: create without a SKU.
		{Patch: catalogwrite.ProductPatch{Name: "Sin SKU"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}},
		// 3: invalid tier.
		{Category: strptr("CocinaNueva"), Patch: catalogwrite.ProductPatch{SKU: "BADTIER-1", Name: "Mala"},
			Tier: catalogwrite.TierInput{Label: "Rota", UnitsPerPack: 0, MinPacks: 1}, PriceCents: new(int64(10))},
		// 4: negative price.
		{Patch: catalogwrite.ProductPatch{SKU: "BADPRICE-1", Name: "Mala"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(-5))},
		// 5: tier ID that is not on the product.
		{Patch: catalogwrite.ProductPatch{SKU: "EXIST-1", Name: "Existente"},
			Tier: catalogwrite.TierInput{ID: 999999, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}},
		// 6: renaming the Unidad tier onto the Caja label it already holds.
		{Patch: catalogwrite.ProductPatch{SKU: "EXIST-1", Name: "Existente"},
			Tier: catalogwrite.TierInput{ID: existTier.ID, Label: "Caja x12", UnitsPerPack: 1, MinPacks: 1}},
		// 7: create NEW-1 in the category row 1 failed to create; the
		// stored category name comes from this first successful row.
		{Category: strptr("Cocinanueva"), Patch: catalogwrite.ProductPatch{SKU: "NEW-1", Name: "Nueva uno"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(100))},
		// 8: second tier for the product row 7 created in this batch.
		{Patch: catalogwrite.ProductPatch{SKU: "NEW-1", Name: "Nueva uno"},
			Tier: catalogwrite.TierInput{Label: "Caja x12", UnitsPerPack: 12, MinPacks: 2}, PriceCents: new(int64(200))},
		// 9: update the preloaded product in place (same IDs, new price).
		{Patch: catalogwrite.ProductPatch{SKU: "EXIST-1", Name: "Existente grande"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(750))},
		// 10+11: accent-variant categories land on one category.
		{Category: strptr("Lámpara LED"), Patch: catalogwrite.ProductPatch{SKU: "NEW-2", Name: "Lámpara", Description: strptr("LED 9W")},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(300))},
		{Category: strptr("Lampara LED"), Patch: catalogwrite.ProductPatch{SKU: "NEW-3", Name: "Lámpara chica"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(150))},
		// 12: category missing from the preload reuses the stored row.
		{Category: strptr("Taller"), Patch: catalogwrite.ProductPatch{SKU: "NEW-4", Name: "Torno"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(400))},
		// 13+14: a product created and then changed within the batch
		// lands once, with the later row's values.
		{Patch: catalogwrite.ProductPatch{SKU: "NEW-5", Name: "Cinco"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, PriceCents: new(int64(500))},
		{Patch: catalogwrite.ProductPatch{SKU: "NEW-5", Name: "Cinco grande"},
			Tier: catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 3, MinPacks: 1}, PriceCents: new(int64(550))},
	}

	applied, errs, err := batch.ApplyRows(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	if applied != 8 {
		t.Fatalf("applied = %d, want 8 (rows 7-14)", applied)
	}
	if len(errs) != 7 {
		t.Fatalf("errs = %+v, want 7 row errors (rows 0-6)", errs)
	}
	wantSKU := []string{"BADCAT-1", "BADSTOCK-1", "", "BADTIER-1", "BADPRICE-1", "EXIST-1", "EXIST-1"}
	for i, rowErr := range errs {
		if rowErr.Index != i || rowErr.SKU != wantSKU[i] {
			t.Fatalf("errs[%d] = %+v, want index %d SKU %q", i, rowErr, i, wantSKU[i])
		}
	}
	if !strings.Contains(errs[0].Err.Error(), "has no usable name") ||
		!strings.Contains(errs[1].Err.Error(), "stock status") ||
		!strings.Contains(errs[2].Err.Error(), "sku and name are required") ||
		!errors.Is(errs[3].Err, pricing.ErrInvalidTier) ||
		!errors.Is(errs[4].Err, catalogwrite.ErrNegativePrice) ||
		!errors.Is(errs[5].Err, catalogwrite.ErrTierNotOnProduct) ||
		!errors.Is(errs[6].Err, catalogwrite.ErrDuplicateTierLabel) {
		t.Fatalf("row errors = %+v, want category/stock/create/tier/price/tier-ID/duplicate-label failures in order", errs)
	}

	productBySKU := func(sku string) models.Product {
		t.Helper()
		p, err := model.Query[models.Product]().
			WhereEq("workspace_id", s.workspace.ID).WhereEq("sku", sku).Sole(ctx)
		if err != nil {
			t.Fatalf("product %s: %v", sku, err)
		}
		return p
	}
	categoryBySlug := func(slug string) models.Category {
		t.Helper()
		c, err := model.Query[models.Category]().
			WhereEq("workspace_id", s.workspace.ID).WhereEq("slug", slug).Sole(ctx)
		if err != nil {
			t.Fatalf("category %s: %v", slug, err)
		}
		return c
	}

	// Rejected rows wrote nothing: 2 seeded + 5 created products, and
	// the category only the successful row 7 created.
	if n, err := model.Query[models.Product]().WhereEq("workspace_id", s.workspace.ID).Count(ctx); err != nil || n != 7 {
		t.Fatalf("products = %d, err %v, want 7", n, err)
	}
	cocina := categoryBySlug("cocinanueva")
	if cocina.Name != "Cocinanueva" {
		t.Fatalf("cocinanueva category name = %q, want the first successful row's %q", cocina.Name, "Cocinanueva")
	}
	lampara := categoryBySlug("lampara-led")

	new1 := productBySKU("NEW-1")
	if new1.CategoryID == nil || *new1.CategoryID != cocina.ID {
		t.Fatalf("NEW-1 category = %v, want cocina %d", new1.CategoryID, cocina.ID)
	}
	tiers := s.tiers(t, new1.ID)
	if len(tiers) != 2 || tiers[0].Label != "Unidad" || tiers[0].SortOrder != 0 ||
		tiers[1].Label != "Caja x12" || tiers[1].SortOrder != 1 {
		t.Fatalf("NEW-1 tiers = %+v, want Unidad then Caja x12", tiers)
	}
	if got := s.price(t, tiers[0].ID); got == nil || *got != 100 {
		t.Fatalf("NEW-1 Unidad price = %v, want 100", got)
	}
	if got := s.price(t, tiers[1].ID); got == nil || *got != 200 {
		t.Fatalf("NEW-1 Caja price = %v, want 200", got)
	}

	updated := productBySKU("EXIST-1")
	if updated.ID != exist.ID || updated.Name != "Existente grande" {
		t.Fatalf("EXIST-1 after batch = %+v, want same ID renamed", updated)
	}
	if updated.CategoryID == nil || *updated.CategoryID != bazar.ID {
		t.Fatalf("EXIST-1 category = %v, want untouched Bazar %d", updated.CategoryID, bazar.ID)
	}
	if got := s.price(t, existTier.ID); got == nil || *got != 750 {
		t.Fatalf("EXIST-1 price = %v, want 750 on the same tier", got)
	}
	if got := s.price(t, existCaja.ID); got == nil || *got != 1200 {
		t.Fatalf("EXIST-1 Caja price = %v, want 1200 (duplicate-label row wrote nothing)", got)
	}

	// The product the batch never touched keeps its stored values.
	untouched := s.tiers(t, other.ID)
	if len(untouched) != 1 || untouched[0].ID != otherTier.ID {
		t.Fatalf("OTHER-1 tiers = %+v, want the seeded tier", untouched)
	}
	if got := s.price(t, otherTier.ID); got == nil || *got != 900 {
		t.Fatalf("OTHER-1 price = %v, want 900", got)
	}

	new2 := productBySKU("NEW-2")
	if new2.CategoryID == nil || *new2.CategoryID != lampara.ID ||
		new2.Description == nil || *new2.Description != "LED 9W" {
		t.Fatalf("NEW-2 = %+v, want lampara category with description", new2)
	}
	new3 := productBySKU("NEW-3")
	if new3.CategoryID == nil || *new3.CategoryID != lampara.ID {
		t.Fatalf("NEW-3 category = %v, want the accent-variant lampara %d", new3.CategoryID, lampara.ID)
	}

	new4 := productBySKU("NEW-4")
	if new4.CategoryID == nil || *new4.CategoryID != taller.ID {
		t.Fatalf("NEW-4 category = %v, want the pre-existing Taller %d", new4.CategoryID, taller.ID)
	}
	if n, err := model.Query[models.Category]().WhereEq("workspace_id", s.workspace.ID).WhereEq("slug", "taller").Count(ctx); err != nil || n != 1 {
		t.Fatalf("taller categories = %d, err %v, want 1", n, err)
	}

	new5 := productBySKU("NEW-5")
	if new5.Name != "Cinco grande" {
		t.Fatalf("NEW-5 name = %q, want the later row's %q", new5.Name, "Cinco grande")
	}
	new5Tiers := s.tiers(t, new5.ID)
	if len(new5Tiers) != 1 || new5Tiers[0].UnitsPerPack != 3 {
		t.Fatalf("NEW-5 tiers = %+v, want one tier with the later row's units", new5Tiers)
	}
	if got := s.price(t, new5Tiers[0].ID); got == nil || *got != 550 {
		t.Fatalf("NEW-5 price = %v, want 550", got)
	}
}

// storedCatalog is every catalog row of a workspace by what it says, not by
// its IDs, so two workspaces can be compared.
func (s writeSetup) storedCatalog(t *testing.T) []string {
	t.Helper()
	type line struct{ Line string }
	rows, err := db.Select[line](s.client.Context(), `
		SELECT 'category ' || slug || '|' || name AS line FROM categories WHERE workspace_id = ?1
		UNION ALL
		SELECT 'product ' || p.sku || '|' || p.name || '|' || coalesce(p.description, '-') || '|' || coalesce(c.slug, '-')
			|| '|' || p.stock_status || '|' || p.active
		FROM products p LEFT JOIN categories c ON c.id = p.category_id WHERE p.workspace_id = ?1
		UNION ALL
		SELECT 'tier ' || p.sku || '|' || t.sort_order || '|' || t.label || '|' || t.units_per_pack || '|' || t.min_packs
			|| '|' || coalesce(i.unit_price_cents, '-')
		FROM packaging_tiers t JOIN products p ON p.id = t.product_id
		LEFT JOIN price_list_items i ON i.packaging_tier_id = t.id WHERE t.workspace_id = ?1
		ORDER BY line`, s.workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = row.Line
	}
	return lines
}

// A row only the database can refuse sends the whole batch through one row
// at a time. That must cost nothing but the refused row: the catalog and the
// other rows' errors come out as if it had never been in the file.
func TestBatchStoresTheSameCatalogRowByRow(t *testing.T) {
	strptr := func(v string) *string { return &v }
	low, off := models.LowStock, false
	unit := catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}
	box := catalogwrite.TierInput{Label: "Caja", UnitsPerPack: 12, MinPacks: 2}
	row := func(category *string, sku, name string, tier catalogwrite.TierInput, price *int64) catalogwrite.Row {
		return catalogwrite.Row{
			Category: category, Patch: catalogwrite.ProductPatch{SKU: sku, Name: name}, Tier: tier, PriceCents: price,
		}
	}
	detailed := row(strptr("Bazar"), "A", "Taza azul", unit, new(int64(150)))
	detailed.Patch.Description, detailed.Patch.StockStatus, detailed.Patch.Active = strptr("Loza"), &low, &off
	first := []catalogwrite.Row{
		row(strptr("Bazar"), "A", "Taza", unit, new(int64(100))),
		row(nil, "B", "Plato", unit, nil),
	}
	second := []catalogwrite.Row{
		row(strptr("Cocina"), "BAD", "Mala", catalogwrite.TierInput{Label: "Rota"}, nil),
		detailed,
		row(nil, "A", "", box, new(int64(1500))),
		row(strptr("Lámpara LED"), "C", "Lámpara", unit, new(int64(300))),
		row(strptr("Lampara LED"), "D", "Lámpara chica", unit, new(int64(-1))),
		row(nil, "C", "Lámpara 9W", catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 3}, new(int64(350))),
		row(strptr("Cocina"), "B", "Plato", unit, new(int64(80))),
	}
	refused := row(strptr("Solo de la fila rechazada"), "REFUSED", "Rechazada", unit, new(int64(1)))

	together, apart := newWriteSetup(t), newWriteSetup(t)
	if _, err := db.Exec(apart.client.Context(), `CREATE TRIGGER refuse BEFORE INSERT ON products
		WHEN NEW.sku = 'REFUSED' BEGIN SELECT RAISE(ABORT, 'refused by the database'); END`); err != nil {
		t.Fatal(err)
	}
	together.apply(t, first...)
	apart.apply(t, first...)

	applied, errs := together.apply(t, second...)
	appliedApart, errsApart := apart.apply(t, slices.Concat(second[:3], []catalogwrite.Row{refused}, second[3:])...)
	if applied != 5 || appliedApart != applied {
		t.Fatalf("applied = %d together and %d apart, want 5 both times", applied, appliedApart)
	}
	if len(errs) != 2 || len(errsApart) != 3 {
		t.Fatalf("errors = %+v together, %+v apart, want 2 and 3", errs, errsApart)
	}
	if errsApart[1].Index != 3 || errsApart[1].SKU != "REFUSED" || !strings.Contains(errsApart[1].Error(), "refused by the database") {
		t.Fatalf("refused row error = %+v", errsApart[1])
	}
	for i, at := range []int{0, 2} {
		got := errsApart[at]
		if got.SKU != errs[i].SKU || got.Error() != errs[i].Error() || got.Index != errs[i].Index+i {
			t.Errorf("error apart = %+v, want %+v moved down %d rows", got, errs[i], i)
		}
	}

	want, got := together.storedCatalog(t), apart.storedCatalog(t)
	if len(want) != 3+3+4 {
		t.Fatalf("stored catalog = %q, want 3 categories, 3 products and 4 tiers", want)
	}
	if !slices.Equal(got, want) {
		t.Errorf("row by row stored\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
