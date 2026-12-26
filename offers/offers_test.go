package offers_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/offers"
	"app/tests"
)

// offerSetup prices four products on a shown list: SKU-1 sells as Unidad
// at 1000 (and a Caja x12 tier with no price), SKU-2 as Bulto x48 at 500
// with a minimum of 2 packs. An inactive and an out-of-stock product pin
// the offered/stock rules. The curated link picks SKU-2, then SKU-1.
type offerSetup struct {
	client     *laraveltest.Client
	workspace  models.Workspace
	shown      models.PriceList
	hidden     models.PriceList
	category   models.Category
	p1         models.Product
	p2         models.Product
	inactive   models.Product
	soldOut    models.Product
	unidad     models.PackagingTier
	unpriced   models.PackagingTier
	bulto      models.PackagingTier
	inactiveTr models.PackagingTier
	soldOutTr  models.PackagingTier
	full       models.CatalogLink
	curated    models.CatalogLink
	hiddenLink models.CatalogLink
}

func newOfferSetup(t testing.TB, with ...laraveltest.Option) offerSetup {
	t.Helper()
	client := tests.New(t, with...)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	shown := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Mayorista"
		pl.ShowPrices = true
	})
	hidden := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Sin precios"
		pl.ShowPrices = false
	})
	category := client.Create(factories.Category.Recycle(ws))
	p1 := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-1"
		p.Name = "Producto 1"
		p.CategoryID = &category.ID
	})
	p2 := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-2"
		p.Name = "Producto 2"
	})
	inactive := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-3"
		p.Name = "Producto 3"
		p.Active = false
	})
	soldOut := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-4"
		p.Name = "Producto 4"
		p.StockStatus = models.OutOfStock
	})
	unidad := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", p1).State(factories.Units("Unidad", 1, 1)))
	unpriced := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", p1).State(factories.Units("Caja x12", 12, 1)))
	bulto := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", p2).State(factories.Units("Bulto x48", 48, 2)))
	inactiveTr := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", inactive).State(factories.Units("Unidad", 1, 1)))
	soldOutTr := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", soldOut).State(factories.Units("Unidad", 1, 1)))
	for tierID, cents := range map[int64]int64{
		unidad.ID: 1000, bulto.ID: 500, inactiveTr.ID: 700, soldOutTr.ID: 300,
	} {
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: ws.ID, PriceListID: shown.ID, PackagingTierID: tierID, UnitPriceCents: cents,
		}); err != nil {
			t.Fatal(err)
		}
	}
	link := func(token string, scope models.LinkScope, list models.PriceList) models.CatalogLink {
		t.Helper()
		row := models.CatalogLink{
			WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
			Token: token, Title: "Catálogo Sur", Scope: scope, Active: true,
		}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	full := link("offer-full", models.ScopeFull, shown)
	curated := link("offer-curated", models.ScopeCurated, shown)
	hiddenLink := link("offer-hidden", models.ScopeFull, hidden)
	for i, product := range []models.Product{p2, p1} {
		if err := model.Create(ctx, &models.CatalogLinkProduct{
			WorkspaceID: ws.ID, CatalogLinkID: curated.ID, ProductID: product.ID, SortOrder: int64(i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	return offerSetup{
		client: client, workspace: ws, shown: shown, hidden: hidden, category: category,
		p1: p1, p2: p2, inactive: inactive, soldOut: soldOut,
		unidad: unidad, unpriced: unpriced, bulto: bulto, inactiveTr: inactiveTr, soldOutTr: soldOutTr,
		full: full, curated: curated, hiddenLink: hiddenLink,
	}
}

func productIDs(products []offers.Product) []int64 {
	ids := make([]int64, 0, len(products))
	for _, product := range products {
		ids = append(ids, product.ID)
	}
	return ids
}

func equalIDs(t *testing.T, got []int64, want ...int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("product ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("product ids = %v, want %v", got, want)
		}
	}
}

func TestProductsFullLinkShowsActiveProductsWithPricedTiersOnly(t *testing.T) {
	s := newOfferSetup(t)
	products, err := offers.New(s.full, s.shown).Products(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, productIDs(products), s.p1.ID, s.p2.ID, s.soldOut.ID)

	first := products[0]
	if first.CategoryID == nil || *first.CategoryID != s.category.ID {
		t.Fatalf("category_id = %v, want %d", first.CategoryID, s.category.ID)
	}
	// The Caja x12 tier has no price in this list, so buyers never see it.
	if len(first.Tiers) != 1 || first.Tiers[0].ID != s.unidad.ID ||
		first.Tiers[0].UnitPriceCents == nil || *first.Tiers[0].UnitPriceCents != "1000" ||
		first.Tiers[0].Hidden {
		t.Fatalf("first product tiers = %+v", first.Tiers)
	}
	if got := products[1].Tiers[0]; got.ID != s.bulto.ID || got.UnitPriceCents == nil ||
		*got.UnitPriceCents != "500" {
		t.Fatalf("second product tier = %+v", got)
	}
	// Out of stock stays on the page; only quoting rejects it.
	last := products[2]
	if last.StockStatus != "out_of_stock" || len(last.Tiers) != 1 {
		t.Fatalf("sold out product = %+v", last)
	}
}

// Products loads tiers and prices in workspace scans grouped in Go, so
// a product with no tiers, and one whose only tier has no price on a
// shown list, must still be listed — with an empty, non-nil tier list.
func TestProductsTierlessAndUnpricedProductsListedWithEmptyTiers(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	bare := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-BARE"
		p.Name = "Sin tiers"
	})
	unpricedOnly := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-UNPRICED"
		p.Name = "Sin precio"
	})
	s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", unpricedOnly).State(factories.Units("Unidad", 1, 1)))

	products, err := offers.New(s.full, s.shown).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []models.Product{bare, unpricedOnly} {
		found := false
		for _, product := range products {
			if product.ID == want.ID {
				found = true
				if product.Tiers == nil || len(product.Tiers) != 0 {
					t.Fatalf("product %s tiers = %v, want empty non-nil list", want.SKU, product.Tiers)
				}
			}
		}
		if !found {
			t.Fatalf("product %s missing from %+v", want.SKU, productIDs(products))
		}
	}
}

// A curated pick naming an inactive product is dropped, exactly as the
// active filter dropped it before the page scan joined picks directly.
func TestProductsCuratedLinkDropsInactivePicks(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: s.curated.ID, ProductID: s.inactive.ID, SortOrder: 9,
	}); err != nil {
		t.Fatal(err)
	}
	products, err := offers.New(s.curated, s.shown).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, productIDs(products), s.p2.ID, s.p1.ID)
}

// A curated link on a hidden list shows every picked tier marked
// hidden with no price, whether or not the tier has a price item.
func TestProductsCuratedHiddenListShowsTiersHidden(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()

	products, err := offers.New(s.curated, s.hidden).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, productIDs(products), s.p2.ID, s.p1.ID)
	bulto := products[0].Tiers[0]
	if bulto.ID != s.bulto.ID || !bulto.Hidden || bulto.UnitPriceCents != nil {
		t.Fatalf("bulto tier = %+v, want hidden unpriced", bulto)
	}
	for _, want := range []models.PackagingTier{s.unidad, s.unpriced} {
		found := false
		for _, tier := range products[1].Tiers {
			if tier.ID == want.ID {
				found = true
				if !tier.Hidden || tier.UnitPriceCents != nil {
					t.Fatalf("tier %+v = %+v, want hidden unpriced", want, tier)
				}
			}
		}
		if !found {
			t.Fatalf("tier %d missing from %+v", want.ID, products[1].Tiers)
		}
	}
}

func TestProductsCuratedLinkKeepsPickOrder(t *testing.T) {
	s := newOfferSetup(t)
	products, err := offers.New(s.curated, s.shown).Products(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, productIDs(products), s.p2.ID, s.p1.ID)
}

func TestProductsHiddenListShowsEveryTierHidden(t *testing.T) {
	s := newOfferSetup(t)
	products, err := offers.New(s.hiddenLink, s.hidden).Products(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, productIDs(products), s.p1.ID, s.p2.ID, s.soldOut.ID)
	tiers := products[0].Tiers
	if len(tiers) != 2 || tiers[0].ID != s.unidad.ID || tiers[1].ID != s.unpriced.ID {
		t.Fatalf("hidden tiers = %+v", tiers)
	}
	for _, tier := range tiers {
		if !tier.Hidden || tier.UnitPriceCents != nil {
			t.Fatalf("hidden tier = %+v, want hidden with no cents", tier)
		}
	}
}

func described(t *testing.T, s offerSetup, p models.Product, text string) {
	t.Helper()
	if err := model.Update(s.client.Context(), &p, db.Values{"description": text}); err != nil {
		t.Fatal(err)
	}
}

func TestDescriptionsFullLinkInLinkOrder(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	described(t, s, s.p1, "Tornillo grande")
	described(t, s, s.p2, "Tornillo chico")
	if err := model.Update(ctx, &s.soldOut, db.Values{"description": "Agotado"}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &s.inactive, db.Values{"description": "Inactivo"}); err != nil {
		t.Fatal(err)
	}

	offer := offers.New(s.full, s.shown)
	rows, err := offer.Descriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("descriptions = %+v, want the 3 active products", rows)
	}
	want := []struct {
		id   int64
		text string
	}{{s.p1.ID, "Tornillo grande"}, {s.p2.ID, "Tornillo chico"}, {s.soldOut.ID, "Agotado"}}
	for i, w := range want {
		if rows[i].ID != w.id || rows[i].Description == nil || *rows[i].Description != w.text {
			t.Fatalf("descriptions[%d] = %+v, want {%d %q}", i, rows[i], w.id, w.text)
		}
	}

	desc, offered, err := offer.Description(ctx, s.p2.ID)
	if err != nil || !offered || desc == nil || *desc != "Tornillo chico" {
		t.Fatalf("Description(p2) = %v, %v, %v", desc, offered, err)
	}
	for _, id := range []int64{s.inactive.ID, 999_999} {
		if _, offered, err := offer.Description(ctx, id); err != nil || offered {
			t.Fatalf("Description(%d) offered = %v, %v, want false", id, offered, err)
		}
	}
	foreign := s.client.Create(factories.Product)
	if _, offered, err := offer.Description(ctx, foreign.ID); err != nil || offered {
		t.Fatalf("Description(foreign) offered = %v, %v, want false", offered, err)
	}
}

func TestDescriptionsCuratedLinkOnlyPicksInPickOrder(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	described(t, s, s.p1, "Primero en el setup, segundo en la selección")
	described(t, s, s.p2, "Primero en la selección")

	offer := offers.New(s.curated, s.shown)
	rows, err := offer.Descriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != s.p2.ID || rows[1].ID != s.p1.ID {
		t.Fatalf("curated descriptions = %+v, want p2 then p1", rows)
	}
	if _, offered, err := offer.Description(ctx, s.soldOut.ID); err != nil || offered {
		t.Fatalf("Description(unpicked) offered = %v, %v, want false", offered, err)
	}
}

func TestDescriptionEmptyAndMissingStayDistinct(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	empty := ""
	bare := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-EMPTY"
		p.Description = &empty
	})

	offer := offers.New(s.full, s.shown)
	desc, offered, err := offer.Description(ctx, bare.ID)
	if err != nil || !offered || desc == nil || *desc != "" {
		t.Fatalf("Description(empty) = %v, %v, %v, want offered empty string", desc, offered, err)
	}
	desc, offered, err = offer.Description(ctx, s.p1.ID)
	if err != nil || !offered || desc != nil {
		t.Fatalf("Description(none) = %v, %v, %v, want offered nil", desc, offered, err)
	}
}

func TestProductsCarriesFirstThumbnail(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	if err := model.Create(ctx, &models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.p2.ID, StoragePath: "products/p2.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	products, err := offers.New(s.full, s.shown).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thumb := products[1].ThumbURL
	if thumb == nil || !strings.Contains(*thumb, "products/p2.jpg") {
		t.Fatalf("thumb_url = %v, want a URL for products/p2.jpg", thumb)
	}
	if products[0].ThumbURL != nil {
		t.Fatalf("thumb_url without image = %v, want nil", *products[0].ThumbURL)
	}
}

// The buyer page keeps only the first image per product, in image order:
// lowest sort_order wins, ties break by lowest id, and a chosen image
// without a thumbnail falls back to its storage path.
func TestProductsFirstThumbnailFollowsImageOrder(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	thumb := "products/late.webp"
	images := []models.ProductImage{
		{WorkspaceID: s.workspace.ID, ProductID: s.p1.ID, StoragePath: "products/late.jpg", ThumbPath: &thumb, SortOrder: 2},
		{WorkspaceID: s.workspace.ID, ProductID: s.p1.ID, StoragePath: "products/first.jpg", SortOrder: 1},
		{WorkspaceID: s.workspace.ID, ProductID: s.p1.ID, StoragePath: "products/tie-loser.jpg", ThumbPath: &thumb, SortOrder: 1},
	}
	for i := range images {
		if err := model.Create(ctx, &images[i]); err != nil {
			t.Fatal(err)
		}
	}
	products, err := offers.New(s.full, s.shown).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := products[0].ThumbURL
	if got == nil || !strings.Contains(*got, "products/first.jpg") {
		t.Fatalf("thumb_url = %v, want a URL for products/first.jpg", got)
	}
}

// A tier's price comes only from the link's own price list: an item in
// another list neither reprices nor duplicates the tier.
func TestProductsPriceJoinIgnoresOtherLists(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	other := s.client.Create(factories.PriceList.Recycle(s.workspace), func(pl *models.PriceList) {
		pl.Name = "Otra"
		pl.ShowPrices = true
	})
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: s.workspace.ID, PriceListID: other.ID, PackagingTierID: s.unidad.ID, UnitPriceCents: 9999,
	}); err != nil {
		t.Fatal(err)
	}
	otherLink := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.full.CreatedByMemberID, PriceListID: other.ID,
		Token: "offer-other", Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &otherLink); err != nil {
		t.Fatal(err)
	}

	shown, err := offers.New(s.full, s.shown).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown[0].Tiers) != 1 || shown[0].Tiers[0].UnitPriceCents == nil || *shown[0].Tiers[0].UnitPriceCents != "1000" {
		t.Fatalf("shown tiers = %+v, want one tier at 1000", shown[0].Tiers)
	}
	priced, err := offers.New(otherLink, other).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(priced[0].Tiers) != 1 || priced[0].Tiers[0].UnitPriceCents == nil || *priced[0].Tiers[0].UnitPriceCents != "9999" {
		t.Fatalf("other tiers = %+v, want one tier at 9999", priced[0].Tiers)
	}
}

func TestOffersFollowsScopeAndActiveRules(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()
	foreign := s.client.Create(factories.Product)

	full := offers.New(s.full, s.shown)
	curated := offers.New(s.curated, s.shown)
	cases := []struct {
		name    string
		offer   offers.Offer
		product int64
		want    bool
	}{
		{"full active", full, s.p1.ID, true},
		{"full inactive", full, s.inactive.ID, false},
		{"full out of stock still offered", full, s.soldOut.ID, true},
		{"full foreign workspace", full, foreign.ID, false},
		{"full missing", full, 999_999, false},
		{"curated picked", curated, s.p2.ID, true},
		{"curated picked second", curated, s.p1.ID, true},
		{"curated unpicked", curated, s.soldOut.ID, false},
		{"curated inactive unpicked", curated, s.inactive.ID, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.offer.Offers(ctx, tt.product)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Offers(%d) = %v, want %v", tt.product, got, tt.want)
			}
		})
	}
}

func TestOffersQueryCount(t *testing.T) {
	var (
		mu      sync.Mutex
		capture bool
		queries []string
	)
	s := newOfferSetup(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
			mu.Lock()
			if capture {
				queries = append(queries, q.SQL)
			}
			mu.Unlock()
		}
	}))
	ctx := s.client.Context()

	// Link the inactive product to the curated link so we cover an inactive
	// product that is still referenced in catalog_link_products.
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: s.curated.ID, ProductID: s.inactive.ID, SortOrder: 2,
	}); err != nil {
		t.Fatal(err)
	}
	foreign := s.client.Create(factories.Product)

	curated := offers.New(s.curated, s.shown)
	full := offers.New(s.full, s.shown)

	cases := []struct {
		name      string
		offer     offers.Offer
		productID int64
		want      bool
	}{
		{"curated active linked", curated, s.p1.ID, true},
		{"curated inactive linked", curated, s.inactive.ID, false},
		{"curated unlinked active", curated, s.soldOut.ID, false},
		{"curated wrong workspace", curated, foreign.ID, false},
		{"full active", full, s.p1.ID, true},
		{"full inactive", full, s.inactive.ID, false},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			mu.Lock()
			queries = nil
			capture = true
			mu.Unlock()

			got, err := tt.offer.Offers(ctx, tt.productID)

			mu.Lock()
			capture = false
			ran := append([]string(nil), queries...)
			mu.Unlock()

			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("Offers(%d) = %v, want %v", tt.productID, got, tt.want)
			}
			t.Logf("%s: %d queries:\n%s", tt.name, len(ran), strings.Join(ran, "\n"))
			if len(ran) != 1 {
				t.Errorf("Offers(%d) ran %d queries, want 1\nqueries:\n%s", tt.productID, len(ran), strings.Join(ran, "\n"))
			}
		})
	}
}

func BenchmarkOffers(b *testing.B) {
	s := newOfferSetup(b)
	ctx := s.client.Context()
	curated := offers.New(s.curated, s.shown)
	full := offers.New(s.full, s.shown)

	b.Run("curated/active_linked", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			ok, err := curated.Offers(ctx, s.p1.ID)
			if err != nil || !ok {
				b.Fatalf("Offers = %v, %v", ok, err)
			}
		}
	})
	b.Run("curated/unlinked_active", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			ok, err := curated.Offers(ctx, s.soldOut.ID)
			if err != nil || ok {
				b.Fatalf("Offers = %v, %v", ok, err)
			}
		}
	})
	b.Run("full/active", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			ok, err := full.Offers(ctx, s.p1.ID)
			if err != nil || !ok {
				b.Fatalf("Offers = %v, %v", ok, err)
			}
		}
	})
}

func TestPriceQuotesShownAndHiddenLists(t *testing.T) {
	s := newOfferSetup(t)
	ctx := s.client.Context()

	priced, err := offers.New(s.full, s.shown).Price(ctx, []offers.Line{
		{TierID: s.unidad.ID, Packs: 2},
		{TierID: s.bulto.ID, Packs: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if priced.Total.Hidden || priced.Total.UnitPrice.Cents != 50_000 {
		t.Fatalf("total = %+v, want 50000 visible cents", priced.Total)
	}
	if len(priced.Items) != 2 || len(priced.Quote.Lines) != 2 {
		t.Fatalf("priced = %+v", priced)
	}
	if item := priced.Items[0]; item.SKU != "SKU-1" || item.TierLabel != "Unidad" ||
		item.Packs != 2 || item.UnitPriceCents != 1000 || item.LineTotalCents != 2000 || item.PricesHidden {
		t.Fatalf("first item = %+v", item)
	}
	if item := priced.Items[1]; item.SKU != "SKU-2" || item.LineTotalCents != 48_000 {
		t.Fatalf("second item = %+v", item)
	}

	// A hidden list needs no price items and keeps every amount hidden.
	priced, err = offers.New(s.hiddenLink, s.hidden).Price(ctx, []offers.Line{
		{TierID: s.unpriced.ID, Packs: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !priced.Total.Hidden {
		t.Fatalf("hidden total = %+v", priced.Total)
	}
	if item := priced.Items[0]; !item.PricesHidden || item.UnitPriceCents != 0 || item.LineTotalCents != 0 {
		t.Fatalf("hidden item = %+v", item)
	}
}

func TestPriceRejectsUnquotableCarts(t *testing.T) {
	cases := []struct {
		name      string
		offer     func(offerSetup) offers.Offer
		lines     func(offerSetup) []offers.Line
		wantErr   error
		wantIndex int
	}{
		{
			name:      "below moq",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return []offers.Line{{TierID: s.bulto.ID, Packs: 1}} },
			wantErr:   offers.ErrBelowMOQ,
			wantIndex: 0,
		},
		{
			name:      "tier without price",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return []offers.Line{{TierID: s.unpriced.ID, Packs: 1}} },
			wantErr:   offers.ErrNoPrice,
			wantIndex: 0,
		},
		{
			name:      "out of stock",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return []offers.Line{{TierID: s.soldOutTr.ID, Packs: 1}} },
			wantErr:   offers.ErrOutOfStock,
			wantIndex: 0,
		},
		{
			name:      "inactive product",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return []offers.Line{{TierID: s.inactiveTr.ID, Packs: 1}} },
			wantErr:   offers.ErrNotOffered,
			wantIndex: 0,
		},
		{
			name:      "curated unpicked beats out of stock",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.curated, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return []offers.Line{{TierID: s.soldOutTr.ID, Packs: 1}} },
			wantErr:   offers.ErrNotOffered,
			wantIndex: 0,
		},
		{
			name:  "foreign tier",
			offer: func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines: func(s offerSetup) []offers.Line {
				return []offers.Line{{TierID: s.client.Create(factories.PackagingTier).ID, Packs: 1}}
			},
			wantErr:   offers.ErrNotOffered,
			wantIndex: 0,
		},
		{
			name:  "curated foreign tier",
			offer: func(s offerSetup) offers.Offer { return offers.New(s.curated, s.shown) },
			lines: func(s offerSetup) []offers.Line {
				return []offers.Line{{TierID: s.client.Create(factories.PackagingTier).ID, Packs: 1}}
			},
			wantErr:   offers.ErrNotOffered,
			wantIndex: 0,
		},
		{
			name:  "curated picked out of stock",
			offer: func(s offerSetup) offers.Offer { return offers.New(s.curated, s.shown) },
			lines: func(s offerSetup) []offers.Line {
				if err := model.Create(s.client.Context(), &models.CatalogLinkProduct{
					WorkspaceID: s.workspace.ID, CatalogLinkID: s.curated.ID, ProductID: s.soldOut.ID, SortOrder: 2,
				}); err != nil {
					panic(err)
				}
				return []offers.Line{{TierID: s.soldOutTr.ID, Packs: 1}}
			},
			wantErr:   offers.ErrOutOfStock,
			wantIndex: 0,
		},
		{
			name:  "duplicate tier",
			offer: func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines: func(s offerSetup) []offers.Line {
				return []offers.Line{{TierID: s.unidad.ID, Packs: 1}, {TierID: s.unidad.ID, Packs: 2}}
			},
			wantErr:   offers.ErrDuplicateTier,
			wantIndex: -1,
		},
		{
			name:      "empty cart",
			offer:     func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines:     func(s offerSetup) []offers.Line { return nil },
			wantErr:   offers.ErrEmptyCart,
			wantIndex: -1,
		},
		{
			name:  "pack count overflow",
			offer: func(s offerSetup) offers.Offer { return offers.New(s.full, s.shown) },
			lines: func(s offerSetup) []offers.Line {
				return []offers.Line{{TierID: s.bulto.ID, Packs: math.MaxInt64/48 + 1}}
			},
			wantErr:   offers.ErrOverflow,
			wantIndex: 0,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			s := newOfferSetup(t)
			priced, err := tt.offer(s).Price(s.client.Context(), tt.lines(s))
			if err == nil {
				t.Fatalf("Price succeeded with %+v, want %v", priced, tt.wantErr)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			var lineErr *offers.Error
			if !errors.As(err, &lineErr) {
				t.Fatalf("err = %T %v, want *offers.Error", err, err)
			}
			if lineErr.Index != tt.wantIndex {
				t.Fatalf("index = %d, want %d (err %v)", lineErr.Index, tt.wantIndex, err)
			}
			if errors.Is(tt.wantErr, offers.ErrBelowMOQ) &&
				(lineErr.ProductName != "Producto 2" || lineErr.TierLabel != "Bulto x48" || lineErr.MinPacks != 2) {
				t.Fatalf("below-MOQ detail = %+v", lineErr)
			}
		})
	}
}
