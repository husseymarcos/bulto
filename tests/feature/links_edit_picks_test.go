package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

type linkChoiceRow struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	SKU    string `json:"sku"`
	Hidden bool   `json:"hidden"`
}

type linkChoicePage struct {
	Data        []linkChoiceRow `json:"data"`
	Picks       []linkChoiceRow `json:"picks"`
	Query       string          `json:"query"`
	CurrentPage int             `json:"current_page"`
	PerPage     int             `json:"per_page"`
	HasMore     bool            `json:"has_more"`
	NextPage    *int            `json:"next_page"`
}

func assertChoiceRows(t *testing.T, label string, got, want []linkChoiceRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %+v, want %+v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %+v, want %+v", label, got, want)
		}
	}
}

func countCatalogLinkProductSelects(qs []string) []string {
	var matched []string
	for _, q := range qs {
		lower := strings.ToLower(q)
		if strings.Contains(lower, "select") && strings.Contains(lower, `from "catalog_link_products"`) {
			matched = append(matched, q)
		}
	}
	return matched
}

func TestCuratedLinkEditDeduplicatesPicksQuery(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := c.Create(factories.PriceList.Recycle(workspace))

	activeA := c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-A"
		p.Name = "Alpha"
		p.Active = true
	})
	activeB := c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-B"
		p.Name = "Beta"
		p.Active = true
	})
	hiddenPicked := c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-HIDDEN-PICK"
		p.Name = "Gamma Hidden Pick"
		p.Active = false
	})
	c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-HIDDEN-UNPICKED"
		p.Name = "Delta Hidden Unpicked"
		p.Active = false
	})

	curatedLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = admin.ID
		l.CreatedByMember = &admin
		l.Scope = models.ScopeCurated
	})
	fullLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = admin.ID
		l.CreatedByMember = &admin
		l.Scope = models.ScopeFull
	})

	wantPicks := []int64{hiddenPicked.ID, activeB.ID, activeA.ID}
	for order, productID := range wantPicks {
		pick := models.CatalogLinkProduct{
			WorkspaceID: workspace.ID, CatalogLinkID: curatedLink.ID,
			ProductID: productID, SortOrder: int64(order),
		}
		if err := model.Create(ctx, &pick); err != nil {
			t.Fatal(err)
		}
	}

	adminClient := c.ActingAs(admin.User)
	linksURL := fmt.Sprintf("/admin/%d/links", workspace.ID)
	curatedEditURL := fmt.Sprintf("%s/%d/edit", linksURL, curatedLink.ID)
	fullEditURL := fmt.Sprintf("%s/%d/edit", linksURL, fullLink.ID)

	// 1. Curated link edit: catalog_link_products SELECT runs once, returning picks and choices (including hidden pick).
	start()
	curatedPage := adminClient.Get(curatedEditURL).AssertOK().AssertInertia("Admin/Links")
	qs := stop()

	pickSelects := countCatalogLinkProductSelects(qs)
	t.Logf("Curated link edit total queries: %d, catalog_link_products selects: %d", len(qs), len(pickSelects))
	if len(pickSelects) != 1 {
		t.Fatalf("curated edit: catalog_link_products selects = %d, want 1\nqueries:\n%s", len(pickSelects), strings.Join(qs, "\n"))
	}

	gotPicks := curatedPage.Prop[[]int64]("link_product_ids")
	if len(gotPicks) != len(wantPicks) {
		t.Fatalf("curated edit: link_product_ids = %v, want %v", gotPicks, wantPicks)
	}
	for i := range wantPicks {
		if gotPicks[i] != wantPicks[i] {
			t.Fatalf("curated edit: link_product_ids = %v, want %v", gotPicks, wantPicks)
		}
	}

	wantCuratedChoices := []linkChoiceRow{
		{ID: activeA.ID, Name: "Alpha", SKU: "SKU-A", Hidden: false},
		{ID: activeB.ID, Name: "Beta", SKU: "SKU-B", Hidden: false},
		{ID: hiddenPicked.ID, Name: "Gamma Hidden Pick", SKU: "SKU-HIDDEN-PICK", Hidden: true},
	}
	gotChoices := curatedPage.Prop[linkChoicePage]("products")
	assertChoiceRows(t, "curated edit: products.data", gotChoices.Data, wantCuratedChoices[:2])
	assertChoiceRows(t, "curated edit: products.picks", gotChoices.Picks, wantCuratedChoices)
	if gotChoices.HasMore || gotChoices.NextPage != nil || gotChoices.CurrentPage != 1 || gotChoices.Query != "" {
		t.Fatalf("curated edit: products page = %+v, want first page without a next page", gotChoices)
	}

	// A search still carries every pick (hidden included), so the editor can
	// remove them; the hidden pick matches by name but stays out of data
	// because it is inactive.
	searched := adminClient.Get(curatedEditURL + "?q=gamma").AssertOK().AssertInertia("Admin/Links")
	searchedPage := searched.Prop[linkChoicePage]("products")
	if len(searchedPage.Data) != 0 || searchedPage.Query != "gamma" {
		t.Fatalf("curated edit search: products = %+v, want empty data for q=gamma", searchedPage)
	}
	assertChoiceRows(t, "curated edit search: products.picks", searchedPage.Picks, wantCuratedChoices)
	bySKU := adminClient.Get(curatedEditURL + "?q=sku-a").AssertOK().AssertInertia("Admin/Links").Prop[linkChoicePage]("products")
	assertChoiceRows(t, "curated edit search by SKU: products.data", bySKU.Data, wantCuratedChoices[:1])

	// products_page walks the choices server-side; the picks ride along.
	page2 := adminClient.Get(curatedEditURL + "?products_page=2").AssertOK().AssertInertia("Admin/Links").Prop[linkChoicePage]("products")
	if page2.CurrentPage != 2 || len(page2.Data) != 0 {
		t.Fatalf("curated edit page 2: products = %+v, want an empty second page", page2)
	}
	assertChoiceRows(t, "curated edit page 2: products.picks", page2.Picks, wantCuratedChoices)

	// 2. Index (link == nil): initial visit skips products and picks; partial reload loads only active products without querying picks.
	start()
	indexPage := adminClient.Get(linksURL).AssertOK().AssertInertia("Admin/Links").AssertPropMissing("products")
	qs = stop()
	if got := countCatalogLinkProductSelects(qs); len(got) != 0 {
		t.Fatalf("index initial: catalog_link_products selects = %d, want 0", len(got))
	}

	start()
	indexPartial := indexPage.ReloadOnly("products").AssertOK().AssertInertia("Admin/Links")
	qs = stop()
	if got := countCatalogLinkProductSelects(qs); len(got) != 0 {
		t.Fatalf("index partial products: catalog_link_products selects = %d, want 0", len(got))
	}
	wantActiveChoices := []linkChoiceRow{
		{ID: activeA.ID, Name: "Alpha", SKU: "SKU-A", Hidden: false},
		{ID: activeB.ID, Name: "Beta", SKU: "SKU-B", Hidden: false},
	}
	gotIndexChoices := indexPartial.Prop[linkChoicePage]("products")
	assertChoiceRows(t, "index partial products.data", gotIndexChoices.Data, wantActiveChoices)
	if len(gotIndexChoices.Picks) != 0 {
		t.Fatalf("index partial products.picks = %+v, want none on the create form", gotIndexChoices.Picks)
	}

	// 3. Full-scope link edit: initial visit omits products; partial reload for both products and link_product_ids queries picks once.
	fullPage := adminClient.Get(fullEditURL).AssertOK().AssertInertia("Admin/Links").AssertPropMissing("products")

	start()
	fullPartial := fullPage.ReloadOnly("products", "link_product_ids").AssertOK().AssertInertia("Admin/Links")
	qs = stop()
	if got := countCatalogLinkProductSelects(qs); len(got) != 1 {
		t.Fatalf("full edit partial: catalog_link_products selects = %d, want 1\nqueries:\n%s", len(got), strings.Join(qs, "\n"))
	}
	gotFullChoices := fullPartial.Prop[linkChoicePage]("products")
	assertChoiceRows(t, "full edit partial products.data", gotFullChoices.Data, wantActiveChoices)
	if len(gotFullChoices.Picks) != 0 {
		t.Fatalf("full edit partial products.picks = %+v, want none for a full link", gotFullChoices.Picks)
	}
}

func BenchmarkCuratedLinkEdit(b *testing.B) {
	c, _, _ := newClientWithQueryLog(b)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := c.Create(factories.PriceList.Recycle(workspace))

	products := make([]models.Product, 50)
	for i := range products {
		products[i] = c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-BENCH-%03d", i)
			p.Name = fmt.Sprintf("Producto %03d", i)
			p.Active = i < 45
		})
	}

	curatedLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = admin.ID
		l.CreatedByMember = &admin
		l.Scope = models.ScopeCurated
	})
	for order := range 20 {
		idx := order
		if order == 19 {
			idx = 45 // include one hidden pick
		}
		pick := models.CatalogLinkProduct{
			WorkspaceID: workspace.ID, CatalogLinkID: curatedLink.ID,
			ProductID: products[idx].ID, SortOrder: int64(order),
		}
		if err := model.Create(ctx, &pick); err != nil {
			b.Fatal(err)
		}
	}

	url := fmt.Sprintf("/admin/%d/links/%d/edit", workspace.ID, curatedLink.ID)
	adminClient := c.ActingAs(admin.User)
	adminClient.Get(url).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		adminClient.Get(url).AssertOK()
	}
}
