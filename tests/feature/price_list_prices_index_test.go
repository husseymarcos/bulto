package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/pricelists"
	"app/tests"
)

func TestPriceListPricesIndexQueriesTiersAndPricesTogether(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User)

	list := client.Create(factories.PriceList.Recycle(workspace))
	svc := pricelists.New(workspace.ID)
	for i := range 5 {
		p := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-IDX-%02d", i)
		})
		u := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Unidad", 1, 1)))
		client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Caja x12", 12, 1)))
		price := int64(1000 + i*100)
		if err := svc.SetPrice(client.Context(), list.ID, u.ID, &price); err != nil {
			t.Fatal(err)
		}
	}

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)

	startCapture()
	client.Get(pricesURL).AssertOK()
	queries := stopCapture()

	listSelects := countTableSelects(queries, "price_lists")
	tierSelects := countTableSelects(queries, "packaging_tiers")
	itemSelects := countTableSelects(queries, "price_list_items")
	t.Logf("GET %s: %d total queries (price_lists=%d, packaging_tiers=%d, price_list_items=%d)",
		pricesURL, len(queries), listSelects, tierSelects, itemSelects)

	if listSelects != 1 {
		t.Errorf("price_lists selects = %d, want 1 (the folded list+tiers+prices query)\nqueries:\n%s", listSelects, strings.Join(queries, "\n"))
	}
	if tierSelects != 0 {
		t.Errorf("standalone packaging_tiers selects = %d, want 0 (expected LEFT JOIN)\nqueries:\n%s", tierSelects, strings.Join(queries, "\n"))
	}
	if itemSelects != 0 {
		t.Errorf("standalone price_list_items selects = %d, want 0 (expected LEFT JOIN)\nqueries:\n%s", itemSelects, strings.Join(queries, "\n"))
	}
}

func TestPriceListPricesIndexTierlessPageRendersList(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-TIERLESS" })

	// The folded query must keep the list row when no tier matches:
	// tier conditions in WHERE would drop it and fake a 404.
	client.Get(fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)).AssertInertia("Admin/Prices").
		AssertProp("list.id", list.ID).
		AssertProp("list.workspace_id", workspace.ID).
		AssertProp("list.name", list.Name).
		AssertProp("list.currency", string(list.Currency)).
		AssertProp("list.show_prices", list.ShowPrices).
		AssertProp("list.is_default", list.IsDefault).
		AssertProp("products.data.0.id", product.ID).
		AssertPropMissing(fmt.Sprintf("prices.%d", product.ID))
}

func TestPriceListPricesIndexUnpricedTiersRenderEmpty(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-UNPRICED" })
	unit := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product).State(factories.Units("Unidad", 1, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 1
	})
	pack := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product).State(factories.Units("Caja x12", 12, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 2
	})

	resp := client.Get(fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)).AssertInertia("Admin/Prices").
		AssertProp("list.id", list.ID)
	prefix := fmt.Sprintf("prices.%d.", product.ID)
	resp.AssertProp(prefix+"0.id", unit.ID).
		AssertProp(prefix+"0.label", "Unidad").
		AssertProp(prefix+"0.unit_price_cents", nil).
		AssertProp(prefix+"0.pack_price_cents", nil).
		AssertProp(prefix+"1.id", pack.ID).
		AssertProp(prefix+"1.label", "Caja x12").
		AssertProp(prefix+"1.unit_price_cents", nil).
		AssertProp(prefix+"1.pack_price_cents", nil)
}

func TestPriceListPricesIndexPageRunsBeforeMissingList404(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User)
	client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-FLIP" })
	url := fmt.Sprintf("/admin/%d/price-lists/999999/prices", workspace.ID)

	// The page loads first to supply product IDs, so its query runs
	// even when the list is missing; a page failure would therefore
	// answer before the 404. No search input fails the page today
	// (an over-length query still 404s below), so execution order is
	// the observable pin.
	startCapture()
	client.Get(url).AssertNotFound()
	queries := stopCapture()
	if got := countTableSelects(queries, "products"); got != 1 {
		t.Errorf("products selects = %d, want 1 (page loads before the list check)\nqueries:\n%s", got, strings.Join(queries, "\n"))
	}
	if got := countTableSelects(queries, "price_lists"); got != 1 {
		t.Errorf("price_lists selects = %d, want 1\nqueries:\n%s", got, strings.Join(queries, "\n"))
	}
	client.Get(url + "?q=" + strings.Repeat("a", 101)).AssertNotFound()
}

func TestPriceListPricesIndexEmptyPageKeepsList404(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	list := client.Create(factories.PriceList.Recycle(workspace))

	// An unparseable list id keeps the route 404.
	client.Get(base + "/price-lists/abc/prices").AssertNotFound()
	// Empty pages keep the 404 too: the list-only load finds nothing.
	client.Get(fmt.Sprintf("%s/price-lists/999999/prices", base)).AssertNotFound()
	// And a good list on an empty page still renders.
	client.Get(fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)).AssertInertia("Admin/Prices").
		AssertProp("list.id", list.ID).
		AssertPropMissing("products.data.0")
}

func BenchmarkPriceListPricesIndex(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User)

	list := client.Create(factories.PriceList.Recycle(workspace))
	svc := pricelists.New(workspace.ID)
	for i := range 25 {
		p := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-BIDX-%03d", i)
		})
		u := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Unidad", 1, 1)))
		client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Caja x12", 12, 1)))
		price := int64(1000 + i*100)
		if err := svc.SetPrice(client.Context(), list.ID, u.ID, &price); err != nil {
			b.Fatal(err)
		}
	}

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)
	client.Get(pricesURL).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		client.Get(pricesURL).AssertOK()
	}
}
