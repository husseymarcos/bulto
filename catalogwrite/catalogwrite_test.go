package catalogwrite_test

import (
	"errors"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/catalogwrite"
	"app/database/factories"
	pricing "app/internal/catalog"
	"app/models"
	"app/pricelists"
	"app/tests"
)

type writeSetup struct {
	client    *laraveltest.Client
	workspace models.Workspace
	writes    catalogwrite.Writer
	list      models.PriceList
}

func newWriteSetup(t *testing.T) writeSetup {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	return writeSetup{
		client: client, workspace: workspace,
		writes: catalogwrite.New(workspace.ID), list: list,
	}
}

func (s writeSetup) price(t *testing.T, tierID int64) *int64 {
	t.Helper()
	item, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("price_list_id", s.list.ID).
		WhereEq("packaging_tier_id", tierID).First(s.client.Context())
	if err != nil {
		return nil
	}
	return &item.UnitPriceCents
}

func (s writeSetup) tiers(t *testing.T, productID int64) []models.PackagingTier {
	t.Helper()
	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("product_id", productID).
		OrderBy("sort_order").OrderBy("id").Get(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return tiers
}

// apply runs rows as an import would, in one fresh batch.
func (s writeSetup) apply(t *testing.T, rows ...catalogwrite.Row) (applied int, errs []catalogwrite.RowError) {
	t.Helper()
	ctx := s.client.Context()
	var categories, skus []string
	for _, row := range rows {
		if row.Category != nil {
			categories = append(categories, *row.Category)
		}
		skus = append(skus, row.Patch.SKU)
	}
	batch, err := s.writes.NewBatch(ctx, s.list.ID, categories, skus)
	if err != nil {
		t.Fatal(err)
	}
	applied, errs, err = batch.ApplyRows(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	return applied, errs
}

func (s writeSetup) product(t *testing.T, sku string) models.Product {
	t.Helper()
	product, err := model.Query[models.Product]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("sku", sku).Sole(s.client.Context())
	if err != nil {
		t.Fatalf("product %s: %v", sku, err)
	}
	return product
}

func (s writeSetup) taza(t *testing.T) models.Product {
	t.Helper()
	return s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU, p.Name = "TAZA-12", "Taza"
	})
}

func (s writeSetup) setPrice(t *testing.T, listID, tierID, value int64) {
	t.Helper()
	if err := pricelists.New(s.workspace.ID).SetPrice(s.client.Context(), listID, tierID, &value); err != nil {
		t.Fatal(err)
	}
}

func TestReimportPreservesCuratedLinkPicks(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	category, description := "Bazar", "Cerámica"
	unit := catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}
	if applied, errs := s.apply(t, catalogwrite.Row{
		Category: &category,
		Patch:    catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza", Description: &description},
		Tier:     unit, PriceCents: new(int64(1000)),
	}); applied != 1 {
		t.Fatalf("first import errors = %+v", errs)
	}
	product := s.product(t, "TAZA-12")
	if product.StockStatus != models.InStock || !product.Active || product.CategoryID == nil {
		t.Fatalf("new product = %+v, want a category and in-stock defaults", product)
	}
	tier := s.tiers(t, product.ID)[0]
	rep := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace))
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: rep.ID, PriceListID: s.list.ID,
		Token: "write-test-token", Title: "Cliente", Scope: models.ScopeCurated, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: link.ID, ProductID: product.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// A second import of the same SKU with a sparse row: the name and
	// price move, everything the row leaves out stays put.
	unit.UnitsPerPack = 2
	if applied, errs := s.apply(t, catalogwrite.Row{
		Patch: catalogwrite.ProductPatch{SKU: "TAZA-12", Name: "Taza grande"},
		Tier:  unit, PriceCents: new(int64(2000)),
	}); applied != 1 {
		t.Fatalf("second import errors = %+v", errs)
	}
	again := s.product(t, "TAZA-12")
	if again.ID != product.ID || again.Name != "Taza grande" {
		t.Fatalf("reimported product = %+v, want same ID renamed", again)
	}
	if again.CategoryID == nil || *again.CategoryID != *product.CategoryID ||
		again.Description == nil || *again.Description != "Cerámica" {
		t.Fatalf("sparse reimport cleared fields: %+v", again)
	}
	tiers := s.tiers(t, again.ID)
	if len(tiers) != 1 || tiers[0].ID != tier.ID || tiers[0].UnitsPerPack != 2 {
		t.Fatalf("rematched tiers = %+v, want the same one updated", tiers)
	}
	if got := s.price(t, tier.ID); got == nil || *got != 2000 {
		t.Fatalf("price after reimport = %v, want 2000", got)
	}
	picked, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("catalog_link_id", link.ID).WhereEq("product_id", product.ID).Exists(ctx)
	if err != nil || !picked {
		t.Fatalf("curated pick intact = %v, err %v", picked, err)
	}
}

func TestSetTiersReordersMatchesAndDeletes(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	product := s.taza(t)
	tiers, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
		{Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1},
		{Label: "Bulto x48", UnitsPerPack: 48, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) != 3 {
		t.Fatalf("tiers = %+v, want 3", tiers)
	}
	unidad, caja, bulto := tiers[0], tiers[1], tiers[2]
	s.setPrice(t, s.list.ID, caja.ID, 1500)

	// Reordering by ID keeps every tier's identity and its price.
	reordered, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: bulto.ID, Label: "Bulto x48", UnitsPerPack: 48, MinPacks: 2},
		{ID: caja.ID, Label: "Caja", UnitsPerPack: 12, MinPacks: 1},
		{ID: unidad.ID, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reordered) != 3 || reordered[0].ID != bulto.ID || reordered[0].SortOrder != 0 ||
		reordered[1].ID != caja.ID || reordered[1].Label != "Caja" || reordered[1].SortOrder != 1 ||
		reordered[2].ID != unidad.ID || reordered[2].SortOrder != 2 {
		t.Fatalf("reordered tiers = %+v", reordered)
	}
	if got := s.price(t, caja.ID); got == nil || *got != 1500 {
		t.Fatalf("price on reordered tier = %v, want 1500 kept", got)
	}

	// Without IDs, tiers match by label (the importer's rule), and
	// tiers the input omits are deleted.
	matched, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) != 1 || matched[0].ID != unidad.ID || matched[0].MinPacks != 3 {
		t.Fatalf("label-matched tiers = %+v, want only the kept Unidad", matched)
	}

	foreign := s.client.Create(factories.PackagingTier)
	_, err = s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: foreign.ID, Label: "Ajena", UnitsPerPack: 1, MinPacks: 1},
	})
	var tierErr *catalogwrite.Error
	if !errors.As(err, &tierErr) || tierErr.Index != 0 || !errors.Is(err, catalogwrite.ErrTierNotOnProduct) {
		t.Fatalf("foreign tier err = %v, want ErrTierNotOnProduct at index 0", err)
	}
}

func TestSetTiersForeignTierLeavesStoredTiersUntouched(t *testing.T) {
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
	s.setPrice(t, s.list.ID, tiers[1].ID, 1500)
	foreign := s.client.Create(factories.PackagingTier)
	_, err = s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: tiers[0].ID, Label: "Unidad grande", UnitsPerPack: 2, MinPacks: 1},
		{ID: foreign.ID, Label: "Ajena", UnitsPerPack: 1, MinPacks: 1},
	})
	var tierErr *catalogwrite.Error
	if !errors.As(err, &tierErr) || tierErr.Index != 1 || !errors.Is(err, catalogwrite.ErrTierNotOnProduct) {
		t.Fatalf("foreign tier err = %v, want ErrTierNotOnProduct at index 1", err)
	}
	stored := s.tiers(t, product.ID)
	if len(stored) != 2 || stored[0].ID != tiers[0].ID || stored[0].Label != "Unidad" ||
		stored[0].UnitsPerPack != 1 || stored[0].SortOrder != 0 ||
		stored[1].ID != tiers[1].ID || stored[1].Label != "Caja x12" || stored[1].SortOrder != 1 {
		t.Fatalf("tiers after rejected write = %+v, want the originals untouched", stored)
	}
	if got := s.price(t, tiers[1].ID); got == nil || *got != 1500 {
		t.Fatalf("price after rejected write = %v, want 1500 kept", got)
	}
}

func TestSetTiersKeepsKeptPricesAndDropsRemovedOnes(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	otherList := s.client.Create(factories.PriceList.Recycle(s.workspace))
	product := s.taza(t)
	tiers, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
		{Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1},
		{Label: "Bulto x48", UnitsPerPack: 48, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	unidad, caja, bulto := tiers[0], tiers[1], tiers[2]
	for _, list := range []models.PriceList{s.list, otherList} {
		for _, tier := range tiers {
			s.setPrice(t, list.ID, tier.ID, 1000)
		}
	}

	// Keep Caja and Unidad (reordered, Caja retitled), drop Bulto,
	// add a new tier. Kept prices survive in both lists; Bulto's go.
	saved, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{ID: caja.ID, Label: "Caja", UnitsPerPack: 12, MinPacks: 2},
		{Label: "Pack x6", UnitsPerPack: 6, MinPacks: 1},
		{ID: unidad.ID, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 3 || saved[0].ID != caja.ID || saved[0].Label != "Caja" || saved[0].SortOrder != 0 ||
		saved[1].ID == 0 || saved[1].Label != "Pack x6" || saved[1].SortOrder != 1 ||
		saved[2].ID != unidad.ID || saved[2].SortOrder != 2 {
		t.Fatalf("saved tiers = %+v", saved)
	}
	stored := s.tiers(t, product.ID)
	if len(stored) != 3 || stored[0].ID != saved[0].ID || stored[1].ID != saved[1].ID || stored[2].ID != saved[2].ID {
		t.Fatalf("stored tiers = %+v, want the returned rows", stored)
	}
	for _, list := range []models.PriceList{s.list, otherList} {
		for _, kept := range []int64{caja.ID, unidad.ID} {
			item, err := model.Query[models.PriceListItem]().
				WhereEq("workspace_id", s.workspace.ID).WhereEq("price_list_id", list.ID).
				WhereEq("packaging_tier_id", kept).First(ctx)
			if err != nil || item.UnitPriceCents != 1000 {
				t.Fatalf("kept price in list %d tier %d = %+v, err %v, want 1000", list.ID, kept, item, err)
			}
		}
		removed, err := model.Query[models.PriceListItem]().
			WhereEq("workspace_id", s.workspace.ID).WhereEq("price_list_id", list.ID).
			WhereEq("packaging_tier_id", bulto.ID).Exists(ctx)
		if err != nil || removed {
			t.Fatalf("removed tier still priced in list %d = %v, err %v, want gone", list.ID, removed, err)
		}
	}
}

func TestInvalidTierIsRejectedBeforeWriting(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	product := s.taza(t)
	kept, err := s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.writes.SetTiers(ctx, product, []catalogwrite.TierInput{
		{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1},
		{Label: "Rota", UnitsPerPack: 12, MinPacks: 0},
	})
	var tierErr *catalogwrite.Error
	if !errors.As(err, &tierErr) || tierErr.Index != 1 || !errors.Is(err, pricing.ErrInvalidTier) {
		t.Fatalf("set invalid tier err = %v, want ErrInvalidTier at index 1", err)
	}
	stored := s.tiers(t, product.ID)
	if len(stored) != 1 || stored[0].ID != kept[0].ID {
		t.Fatalf("tiers after rejected write = %+v, want the original kept", stored)
	}
}

func TestSlugIsTheOneImplementation(t *testing.T) {
	cases := map[string]string{
		"Bazar":       "bazar",
		"  Bazar  ":   "bazar",
		"Lámpara LED": "lampara-led",
		"Caja x12":    "caja-x12",
		"Ünïcödé":     "unicode",
		"Ferretería":  "ferreteria",
		"!!!":         "",
		"BAZAR":       "bazar",
	}
	for in, want := range cases {
		if got := catalogwrite.Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}

	s := newWriteSetup(t)
	ctx := s.client.Context()
	// The editor's submitted slug normalizes through the same Slug.
	if _, err := s.writes.SaveCategory(ctx, models.Category{}, "Cocina", "COCINA"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.writes.SaveCategory(ctx, models.Category{}, "Otra", "cocina")
	if !errors.Is(err, catalogwrite.ErrSlugInUse) {
		t.Fatalf("duplicate slug err = %v (saved %+v), want ErrSlugInUse", err, saved)
	}
}

func TestSaveProductMakesASKUWhenItIsBlank(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	save := func(product models.Product, name string) models.Product {
		t.Helper()
		saved, err := s.writes.SaveProduct(ctx, product, catalogwrite.ProductInput{
			Name: name, StockStatus: models.InStock, Active: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	first := save(models.Product{}, "Lámpara LED 9W")
	for _, c := range []struct{ name, want string }{
		{"Lámpara LED 9W", "LAMPARA-LED-9W-2"},
		{"Lámpara LED 9W", "LAMPARA-LED-9W-3"},
		{"Lámpara", "LAMPARA"},
		{"¿?", "PRODUCTO"},
	} {
		if got := save(models.Product{}, c.name).SKU; got != c.want {
			t.Errorf("SKU for %q = %q, want %q", c.name, got, c.want)
		}
	}
	if got := save(first, "Otro nombre").SKU; got != "LAMPARA-LED-9W" {
		t.Errorf("SKU after renaming = %q, want the stored LAMPARA-LED-9W", got)
	}
}

func TestSaveProductRejectsDuplicateSKUAndForeignCategory(t *testing.T) {
	s := newWriteSetup(t)
	ctx := s.client.Context()
	full := catalogwrite.ProductInput{SKU: "TAZA-12", Name: "Taza", StockStatus: models.InStock, Active: true}
	product, err := s.writes.SaveProduct(ctx, models.Product{}, full)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.writes.SaveProduct(ctx, models.Product{}, full); !errors.Is(err, catalogwrite.ErrSKUInUse) {
		t.Fatalf("duplicate create err = %v, want ErrSKUInUse", err)
	}
	foreignCategory := s.client.Create(factories.Category)
	withForeign := full
	withForeign.SKU = "OTRA-1"
	withForeign.CategoryID = &foreignCategory.ID
	if _, err := s.writes.SaveProduct(ctx, product, withForeign); !errors.Is(err, catalogwrite.ErrCategoryNotFound) {
		t.Fatalf("foreign category err = %v, want ErrCategoryNotFound", err)
	}
	// Renaming the SKU of the same product is not a duplicate.
	renamed := full
	renamed.SKU = "TAZA-13"
	if _, err := s.writes.SaveProduct(ctx, product, renamed); err != nil {
		t.Fatalf("rename own SKU: %v", err)
	}
	// A valid category plus a free SKU saves cleanly (both verdict bits 0),
	// and a taken SKU under a valid category still reports the SKU.
	category, err := s.writes.SaveCategory(ctx, models.Category{}, "Bazar", "bazar")
	if err != nil {
		t.Fatal(err)
	}
	withCategory := renamed
	withCategory.CategoryID = &category.ID
	if _, err := s.writes.SaveProduct(ctx, product, withCategory); err != nil {
		t.Fatalf("save with valid category: %v", err)
	}
	if _, err := s.writes.SaveProduct(ctx, models.Product{}, withCategory); !errors.Is(err, catalogwrite.ErrSKUInUse) {
		t.Fatalf("duplicate SKU with valid category err = %v, want ErrSKUInUse", err)
	}
}
