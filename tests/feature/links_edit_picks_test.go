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
	gotChoices := curatedPage.Prop[[]linkChoiceRow]("products")
	if len(gotChoices) != len(wantCuratedChoices) {
		t.Fatalf("curated edit: products = %+v, want %+v", gotChoices, wantCuratedChoices)
	}
	for i := range wantCuratedChoices {
		if gotChoices[i] != wantCuratedChoices[i] {
			t.Fatalf("curated edit: products[%d] = %+v, want %+v", i, gotChoices[i], wantCuratedChoices[i])
		}
	}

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
	gotIndexChoices := indexPartial.Prop[[]linkChoiceRow]("products")
	if len(gotIndexChoices) != len(wantActiveChoices) {
		t.Fatalf("index partial products = %+v, want %+v", gotIndexChoices, wantActiveChoices)
	}
	for i := range wantActiveChoices {
		if gotIndexChoices[i] != wantActiveChoices[i] {
			t.Fatalf("index partial products[%d] = %+v, want %+v", i, gotIndexChoices[i], wantActiveChoices[i])
		}
	}

	// 3. Full-scope link edit: initial visit omits products; partial reload for both products and link_product_ids queries picks once.
	fullPage := adminClient.Get(fullEditURL).AssertOK().AssertInertia("Admin/Links").AssertPropMissing("products")

	start()
	fullPartial := fullPage.ReloadOnly("products", "link_product_ids").AssertOK().AssertInertia("Admin/Links")
	qs = stop()
	if got := countCatalogLinkProductSelects(qs); len(got) != 1 {
		t.Fatalf("full edit partial: catalog_link_products selects = %d, want 1\nqueries:\n%s", len(got), strings.Join(qs, "\n"))
	}
	gotFullChoices := fullPartial.Prop[[]linkChoiceRow]("products")
	if len(gotFullChoices) != len(wantActiveChoices) {
		t.Fatalf("full edit partial products = %+v, want %+v", gotFullChoices, wantActiveChoices)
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
