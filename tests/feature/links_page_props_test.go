package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
)

type pickerRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

type pickerPage struct {
	Data    []pickerRow `json:"data"`
	Picks   []pickerRow `json:"picks"`
	HasMore bool        `json:"has_more"`
}

// The links page picker renders only id, name, and sku, so the products
// prop must carry exactly those fields for one page of this workspace's
// active products, ordered by name then id, with the link's picks alongside
// in full. Index and full-link edit omit products on initial visits and load
// them on partial reload; curated-link edit sends them eagerly because its
// picker is open immediately.
func TestLinksPagePickerPropsAreLeanScopedAndOrdered(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	long := strings.Repeat("Descripción larga del producto. ", 40)

	betaFirst := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-BETA-1"
		p.Name = "Beta"
		p.Description = &long
	})
	alpha := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-ALPHA"
		p.Name = "Alpha"
		p.Description = &long
	})
	betaSecond := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-BETA-2"
		p.Name = "Beta"
		p.Description = &long
	})
	s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.Name = "Aardvark inactive"
		p.Active = false
	})
	s.client.Create(factories.Product, func(p *models.Product) {
		p.Name = "Aardvark foreign"
	})

	fullLink := s.createLink(t, func(l *models.CatalogLink) { l.Scope = models.ScopeFull })
	curatedLink := s.createLink(t, func(l *models.CatalogLink) { l.Scope = models.ScopeCurated })
	for order, productID := range []int64{betaSecond.ID, alpha.ID} {
		pick := models.CatalogLinkProduct{
			WorkspaceID: s.workspace.ID, CatalogLinkID: curatedLink.ID,
			ProductID: productID, SortOrder: int64(order),
		}
		if err := model.Create(ctx, &pick); err != nil {
			t.Fatal(err)
		}
	}

	admin := s.client.ActingAs(s.admin.User)
	linksURL := s.base + "/links"
	fullEditURL := fmt.Sprintf("%s/%d/edit", linksURL, fullLink.ID)
	curatedEditURL := fmt.Sprintf("%s/%d/edit", linksURL, curatedLink.ID)

	wantOrder := []pickerRow{
		{ID: alpha.ID, Name: "Alpha", SKU: "SKU-ALPHA"},
		{ID: betaFirst.ID, Name: "Beta", SKU: "SKU-BETA-1"},
		{ID: betaSecond.ID, Name: "Beta", SKU: "SKU-BETA-2"},
	}

	assertPickerProducts := func(label string, res *webtest.Response, wantPicks []pickerRow) {
		t.Helper()
		page := res.Prop[pickerPage]("products")
		rows := page.Data
		if len(rows) != 9 {
			t.Fatalf("%s: products.data = %d rows, want 9 active in-workspace products", label, len(rows))
		}
		for i, want := range wantOrder {
			if rows[i] != want {
				t.Fatalf("%s: products.data.%d = %+v, want %+v (name, id order)", label, i, rows[i], want)
			}
		}
		if len(page.Picks) != len(wantPicks) {
			t.Fatalf("%s: products.picks = %+v, want %+v", label, page.Picks, wantPicks)
		}
		for i, want := range wantPicks {
			if page.Picks[i] != want {
				t.Fatalf("%s: products.picks.%d = %+v, want %+v", label, i, page.Picks[i], want)
			}
		}
		for _, field := range []string{"description", "category_id", "stock_status", "active", "sort_order", "workspace_id", "created_at", "updated_at"} {
			res.AssertPropMissing("products.data.0." + field)
		}
	}

	// Initial visits to index and full-link edit do not query or serialize products.
	for _, url := range []string{linksURL, fullEditURL} {
		initial := admin.Get(url).AssertInertia("Admin/Links").AssertPropMissing("products")

		// Partial reload for products returns lean, scoped, ordered rows without links/lists.
		res := initial.ReloadOnly("products").AssertInertia("Admin/Links")
		res.AssertPropMissing("links")
		res.AssertPropMissing("lists")
		assertPickerProducts(url+" partial", res, nil)
	}

	// Curated-link edit renders the picker immediately, so products and picks arrive together.
	res := admin.Get(curatedEditURL).AssertInertia("Admin/Links").
		AssertProp("link_product_ids.0", betaSecond.ID).
		AssertProp("link_product_ids.1", alpha.ID)
	assertPickerProducts(curatedEditURL, res, []pickerRow{
		{ID: alpha.ID, Name: "Alpha", SKU: "SKU-ALPHA"},
		{ID: betaSecond.ID, Name: "Beta", SKU: "SKU-BETA-2"},
	})
}

// Both admin (workspace-wide) and rep (member-scoped) catalog_links listings
// order by created_at DESC, id DESC LIMIT 31; each must walk a composite index
// without building a temporary B-tree for ORDER BY.
func TestCatalogLinksListingQueriesWalkIndexesWithoutTempSort(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()

	type planRow struct {
		Detail string `db:"detail"`
	}
	for _, tc := range []struct {
		name string
		sql  string
		args []any
	}{
		{
			name: "admin_index",
			sql:  `EXPLAIN QUERY PLAN SELECT * FROM catalog_links WHERE workspace_id = ? ORDER BY created_at DESC, id DESC LIMIT 31 OFFSET 0`,
			args: []any{s.workspace.ID},
		},
		{
			name: "rep_index",
			sql:  `EXPLAIN QUERY PLAN SELECT * FROM catalog_links WHERE workspace_id = ? AND created_by_member_id = ? ORDER BY created_at DESC, id DESC LIMIT 31 OFFSET 0`,
			args: []any{s.workspace.ID, s.rep.ID},
		},
	} {
		rows, err := db.Select[planRow](ctx, tc.sql, tc.args...)
		if err != nil {
			t.Fatal(err)
		}
		var details []string
		for _, row := range rows {
			details = append(details, row.Detail)
			if strings.Contains(row.Detail, "TEMP B-TREE") {
				t.Fatalf("%s: unexpected temp sort in plan: %v", tc.name, details)
			}
		}
		if len(details) == 0 || !strings.Contains(details[0], "USING INDEX") {
			t.Fatalf("%s: expected index scan, got %v", tc.name, details)
		}
	}
}

func TestLinksIndexLoadsPriceListInOneQuery(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ws := c.Create(factories.Workspace)
	rep := c.Create(factories.WorkspaceMember.Recycle(ws))
	list := c.Create(factories.PriceList.Recycle(ws))
	link := c.Create(factories.CatalogLink.Recycle(ws).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID, l.CreatedByMember = rep.ID, &rep
		l.PinHash = new("private-hash")
	})
	initial := c.ActingAs(rep.User).Get(fmt.Sprintf("/admin/%d/links", ws.ID)).AssertInertia("Admin/Links")
	start()
	res := initial.ReloadOnly("links").AssertInertia("Admin/Links")
	queries := stop()
	t.Logf("%q", queries)
	t.Logf("%+v", res.Prop[map[string]any]("links"))
	res.AssertPropMissing("lists").AssertProp("links.data.0.id", link.ID).
		AssertProp("links.data.0.price_list.id", list.ID).
		AssertProp("links.data.0.price_list.name", list.Name).
		AssertPropMissing("links.data.0.pin_hash").
		AssertPropMissing("links.data.0.created_by_member")
}
