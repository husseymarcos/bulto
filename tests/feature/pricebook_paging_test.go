package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/offers"
	"app/tests"
)

func priceBookData(t *testing.T, res *webtest.Response) []offers.Product {
	t.Helper()
	return res.Prop[[]offers.Product]("products.data")
}

// The price book ships one page of priced products at a time and searches
// on the server: page 2 continues page 1 in catalog order, a search
// narrows every page, and the prices match the full-catalog offer.
func TestPriceBookPagesAndSearchesOnTheServer(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	url := s.base + "/price-book"

	var created []models.Product
	for i := range 54 {
		product := models.Product{
			WorkspaceID: s.workspace.ID,
			SKU:         fmt.Sprintf("SKU-%04d", i+100),
			Name:        fmt.Sprintf("Producto paginado %02d", i+1),
			StockStatus: models.InStock, Active: true,
		}
		if err := model.Create(ctx, &product); err != nil {
			t.Fatal(err)
		}
		created = append(created, product)
	}
	accented := models.Product{
		WorkspaceID: s.workspace.ID, SKU: "SKU-9999", Name: "Tornillo Ñandú especial",
		StockStatus: models.InStock, Active: true,
	}
	if err := model.Create(ctx, &accented); err != nil {
		t.Fatal(err)
	}

	// The first paginado product has a priced tier with a pack price; the
	// second has a tier with no price in the list.
	pricedTier := models.PackagingTier{
		WorkspaceID: s.workspace.ID, ProductID: created[0].ID,
		Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1,
	}
	if err := model.Create(ctx, &pricedTier); err != nil {
		t.Fatal(err)
	}
	pack := int64(5000)
	if err := db.Table("price_list_items").Insert(ctx, db.Values{
		"workspace_id": s.workspace.ID, "price_list_id": s.list.ID,
		"packaging_tier_id": pricedTier.ID, "unit_price_cents": 1234, "pack_price_cents": pack,
	}); err != nil {
		t.Fatal(err)
	}
	unpriced := models.PackagingTier{
		WorkspaceID: s.workspace.ID, ProductID: created[1].ID,
		Label: "Unidad", UnitsPerPack: 1, MinPacks: 1,
	}
	if err := model.Create(ctx, &unpriced); err != nil {
		t.Fatal(err)
	}

	rep := s.repClient()
	get := func(query string) *webtest.Response {
		return rep.Get(url + query).AssertOK().AssertInertia("Admin/PriceBook")
	}

	// 6 setup products + 54 paginado + 1 accented = 61 active, in id order.
	all := append(append([]models.Product{}, s.products...), created...)
	all = append(all, accented)

	page1 := get("")
	data1 := priceBookData(t, page1)
	if len(data1) != 50 || data1[0].ID != all[0].ID || data1[49].ID != all[49].ID {
		t.Fatalf("page 1 = %d rows, first/last ids %v/%v, want 50 rows %d/%d",
			len(data1), data1[0].ID, data1[len(data1)-1].ID, all[0].ID, all[49].ID)
	}
	if page1.Prop[*string]("products.prev_page_url") != nil {
		t.Error("page 1 has a previous page")
	}
	next := page1.Prop[*string]("products.next_page_url")
	if next == nil || !strings.Contains(*next, "page=2") ||
		!strings.Contains(*next, fmt.Sprintf("price_list_id=%d", s.list.ID)) {
		t.Fatalf("next_page_url = %v, want page 2 of the selected list", next)
	}

	page2 := get("?page=2")
	data2 := priceBookData(t, page2)
	if len(data2) != 11 || data2[0].ID != all[50].ID || data2[10].ID != all[60].ID {
		t.Fatalf("page 2 = %d rows, want 11 continuing the order", len(data2))
	}
	if page2.Prop[*string]("products.next_page_url") != nil {
		t.Error("last page has a next page")
	}
	if prev := page2.Prop[*string]("products.prev_page_url"); prev == nil || !strings.Contains(*prev, "page=1") {
		t.Fatalf("prev_page_url = %v, want page 1", prev)
	}

	// Past the end: an empty page that still links back.
	page3 := get("?page=3")
	if data3 := priceBookData(t, page3); len(data3) != 0 {
		t.Fatalf("page 3 = %d rows, want 0", len(data3))
	}
	if page3.Prop[*string]("products.prev_page_url") == nil {
		t.Error("page past the end lost its previous link")
	}

	// Search narrows across pages and echoes the query; the plural finds
	// the singular, an SKU fragment finds its product, and accents fold.
	search2 := get("?q=paginados&page=2")
	search2.AssertProp("search", "paginados")
	if got := priceBookData(t, search2); len(got) != 4 {
		t.Fatalf("search page 2 = %d rows, want 4 of 54 matches", len(got))
	}
	if prev := search2.Prop[*string]("products.prev_page_url"); prev == nil || !strings.Contains(*prev, "q=paginados") {
		t.Fatalf("search prev_page_url = %v, want it to keep the query", prev)
	}
	bySKU := get("?q=sku-0107")
	if got := priceBookData(t, bySKU); len(got) != 1 || got[0].ID != created[7].ID {
		t.Fatalf("SKU search = %+v, want only %s", got, created[7].SKU)
	}
	byAccent := get("?q=nandu")
	if got := priceBookData(t, byAccent); len(got) != 1 || got[0].ID != accented.ID {
		t.Fatalf("accent search = %+v, want only the Ñandú product", got)
	}
	none := get("?q=zzz-inexistente")
	none.AssertProp("search", "zzz-inexistente")
	if got := priceBookData(t, none); len(got) != 0 {
		t.Fatalf("no-match search = %d rows, want 0", len(got))
	}

	// The priced row on the searched page carries the same tier and prices
	// as the full-catalog offer for this list.
	row := priceBookData(t, get("?q=sku-0100"))[0]
	if len(row.Tiers) != 1 || row.Tiers[0].ID != pricedTier.ID ||
		row.Tiers[0].UnitPriceCents == nil || *row.Tiers[0].UnitPriceCents != "1234" ||
		row.Tiers[0].PackPriceCents == nil || *row.Tiers[0].PackPriceCents != "5000" {
		t.Fatalf("priced row tiers = %+v, want unit 1234 / pack 5000", row.Tiers)
	}
	full, err := offers.ForPriceList(s.list).Products(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var fullRow *offers.Product
	for i := range full {
		if full[i].ID == created[0].ID {
			fullRow = &full[i]
		}
	}
	if fullRow == nil || len(fullRow.Tiers) != 1 ||
		*fullRow.Tiers[0].UnitPriceCents != *row.Tiers[0].UnitPriceCents ||
		*fullRow.Tiers[0].PackPriceCents != *row.Tiers[0].PackPriceCents {
		t.Fatalf("full offer row = %+v, want the same prices as the page", fullRow)
	}
	unpricedRow := priceBookData(t, get("?q=sku-0101"))[0]
	if len(unpricedRow.Tiers) != 0 {
		t.Fatalf("unpriced tier shown on the page: %+v", unpricedRow.Tiers)
	}
}

// A partial reload — what a list switch or a search sends — carries only
// the props it asked for, one page of products at a time.
func TestPriceBookPartialReloadCarriesJustThePage(t *testing.T) {
	s := newLinksSetup(t)
	url := s.base + "/price-book"
	rep := s.repClient()

	html := rep.Get(url).AssertOK().Body
	_, rest, _ := strings.Cut(html, `type="application/json">`)
	encoded, _, _ := strings.Cut(rest, "</script>")
	var page struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		t.Fatal(err)
	}
	visit := rep.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", page.Version)
	readProps := func(body string) map[string]json.RawMessage {
		t.Helper()
		var got struct {
			Props map[string]json.RawMessage `json:"props"`
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%v in %.200s", err, body)
		}
		return got.Props
	}

	partial := visit.WithHeader("X-Inertia-Partial-Component", "Admin/PriceBook").
		WithHeader("X-Inertia-Partial-Data", "products,search").
		Get(fmt.Sprintf("%s?price_list_id=%d&q=producto", url, s.list.ID)).AssertOK()
	props := readProps(partial.Body)
	if props["products"] == nil || props["search"] == nil {
		t.Fatalf("partial props = %v, want products and search", keys(props))
	}
	if props["lists"] != nil || props["list"] != nil || props["workspace"] != nil {
		t.Fatalf("partial props = %v, want no lists/list/workspace", keys(props))
	}
	var got struct {
		Data []offers.Product `json:"data"`
	}
	if err := json.Unmarshal(props["products"], &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Data) != len(s.products) {
		t.Fatalf("partial page = %d rows, want %d", len(got.Data), len(s.products))
	}

	onlyList := visit.WithHeader("X-Inertia-Partial-Component", "Admin/PriceBook").
		WithHeader("X-Inertia-Partial-Data", "list").
		Get(url).AssertOK()
	props = readProps(onlyList.Body)
	if props["products"] != nil || props["list"] == nil {
		t.Fatalf("list-only partial props = %v, want list and no products", keys(props))
	}
}

func keys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Empty workspace, a workspace with no lists, and a list that hides
// prices all answer with an empty or hidden-priced page, never an error.
func TestPriceBookEmptyNoListsAndHiddenPrices(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	rep := client.ActingAs(member.User)
	base := fmt.Sprintf("/admin/%d/price-book", workspace.ID)

	rep.Get(base).AssertOK().AssertInertia("Admin/PriceBook").
		AssertProp("list", nil).
		AssertProp("products.data", []offers.Product{}).
		AssertProp("products.prev_page_url", nil).
		AssertProp("products.next_page_url", nil)

	list := client.Create(factories.PriceList.Recycle(workspace), func(pl *models.PriceList) {
		pl.Name = "Oculta"
		pl.ShowPrices = false
	})
	rep.Get(base).AssertOK().AssertInertia("Admin/PriceBook").
		AssertProp("list.id", list.ID).
		AssertProp("products.data", []offers.Product{})

	s := newLinksSetup(t)
	ctx := s.client.Context()
	tier := models.PackagingTier{
		WorkspaceID: s.workspace.ID, ProductID: s.products[0].ID,
		Label: "Unidad", UnitsPerPack: 1, MinPacks: 1,
	}
	if err := model.Create(ctx, &tier); err != nil {
		t.Fatal(err)
	}
	hidden := s.client.Create(factories.PriceList.Recycle(s.workspace), func(pl *models.PriceList) {
		pl.Name = "Oculta"
		pl.ShowPrices = false
	})
	if err := db.Table("price_list_items").Insert(ctx, db.Values{
		"workspace_id": s.workspace.ID, "price_list_id": hidden.ID,
		"packaging_tier_id": tier.ID, "unit_price_cents": 999,
	}); err != nil {
		t.Fatal(err)
	}
	res := s.repClient().Get(fmt.Sprintf("%s?price_list_id=%d", s.base+"/price-book", hidden.ID)).
		AssertOK().AssertInertia("Admin/PriceBook").
		AssertProp("products.data.0.tiers.0.unit_price_cents", nil).
		AssertProp("products.data.0.tiers.0.hidden", true)
	data := priceBookData(t, res)
	if len(data) == 0 || len(data[1].Tiers) != 0 {
		t.Fatalf("page = %+v, want the tierless second product to have no tiers", data)
	}
}

// One page load reads the pricebook tables in three statements — price
// lists, the paginated full product rows, and their tiers (before, the
// page paid a fourth to refetch the ids it had just paged). A search
// adds catalogsearch's Filter scan, for four.
func TestPriceBookPageReadsEachTableOnce(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ws := c.Create(factories.Workspace)
	member := c.Create(factories.WorkspaceMember.Recycle(ws))
	c = c.ActingAs(member.User)
	list := c.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	first := c.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU, p.Name, p.Active = "PIN-1", "Producto pinned 1", true
	})
	c.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU, p.Name, p.Active = "PIN-2", "Producto pinned 2", true
	})
	thumb := "products/pinned-thumb.webp"
	c.Create(factories.ProductImage.For("product", first), func(i *models.ProductImage) {
		i.StoragePath, i.ThumbPath = "products/pinned.jpg", &thumb
	})
	tier := c.Create(factories.PackagingTier.For("product", first))
	if err := db.Table("price_list_items").Insert(c.Context(), db.Values{
		"workspace_id": ws.ID, "price_list_id": list.ID,
		"packaging_tier_id": tier.ID, "unit_price_cents": 1234,
	}); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("/admin/%d/price-book?price_list_id=%d", ws.ID, list.ID)

	start()
	res := c.Get(url).AssertOK().AssertInertia("Admin/PriceBook").
		AssertProp("products.data.0.thumb_url", "http://example.com/storage/products/pinned-thumb.webp").
		AssertProp("products.data.0.tiers.0.unit_price_cents", "1234")
	checkProductQueries(t, stop(), 3)
	if data := priceBookData(t, res); len(data) != 2 || data[0].ID != first.ID {
		t.Fatalf("page = %+v, want the 2 pinned products in order", data)
	}

	start()
	c.Get(url + "&q=pinned").AssertOK().AssertInertia("Admin/PriceBook")
	checkProductQueries(t, stop(), 4)
}
