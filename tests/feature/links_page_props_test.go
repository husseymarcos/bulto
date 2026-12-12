package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

type pickerRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

// The links page picker renders only id, name, and sku, so the products
// prop must carry exactly those fields for this workspace's active
// products, ordered by name then id.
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

	link := s.createLink(t, func(l *models.CatalogLink) { l.Scope = models.ScopeCurated })
	for order, productID := range []int64{betaSecond.ID, alpha.ID} {
		pick := models.CatalogLinkProduct{
			WorkspaceID: s.workspace.ID, CatalogLinkID: link.ID,
			ProductID: productID, SortOrder: int64(order),
		}
		if err := model.Create(ctx, &pick); err != nil {
			t.Fatal(err)
		}
	}

	admin := s.client.ActingAs(s.admin.User)
	linksURL := s.base + "/links"
	for _, url := range []string{linksURL, fmt.Sprintf("%s/%d/edit", linksURL, link.ID)} {
		res := admin.Get(url).AssertInertia("Admin/Links")
		rows := res.Prop[[]pickerRow]("products")
		if len(rows) != 9 {
			t.Fatalf("%s: products = %d rows, want 9 active in-workspace products", url, len(rows))
		}
		wantOrder := []pickerRow{
			{ID: alpha.ID, Name: "Alpha", SKU: "SKU-ALPHA"},
			{ID: betaFirst.ID, Name: "Beta", SKU: "SKU-BETA-1"},
			{ID: betaSecond.ID, Name: "Beta", SKU: "SKU-BETA-2"},
		}
		for i, want := range wantOrder {
			if rows[i] != want {
				t.Fatalf("%s: products.%d = %+v, want %+v (name, id order)", url, i, rows[i], want)
			}
		}
		for _, field := range []string{"description", "category_id", "stock_status", "active", "sort_order", "workspace_id", "created_at", "updated_at"} {
			res.AssertPropMissing("products.0." + field)
		}
	}

	admin.Get(fmt.Sprintf("%s/%d/edit", linksURL, link.ID)).AssertInertia("Admin/Links").
		AssertProp("link_product_ids.0", betaSecond.ID).
		AssertProp("link_product_ids.1", alpha.ID)
}
