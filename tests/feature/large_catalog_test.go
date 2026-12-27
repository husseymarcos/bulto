package feature_test

import (
	"fmt"
	"os"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestClosedPackPriceReachesTheBuyerAndTheOrder(t *testing.T) {
	s := newQuoteSetup(t)
	admin := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace).State(factories.Admin))
	client := s.client.NewBrowser().ActingAs(admin.User)
	base := fmt.Sprintf("/admin/%d", s.workspace.ID)
	pricesURL := fmt.Sprintf("%s/price-lists/%d/prices", base, s.list.ID)
	put := func(tier models.PackagingTier, body map[string]any) *webtest.Response {
		return client.From(pricesURL).PutJSON(fmt.Sprintf("%s/%d", pricesURL, tier.ID), body)
	}
	put(s.bulto, map[string]any{"pack_price": "1.000"}).AssertRedirectBack()
	put(s.bulto, map[string]any{"pack_price": "gratis"}).AssertUnprocessable().AssertInvalid("pack_price")
	put(s.bulto, map[string]any{}).AssertUnprocessable()
	prop := fmt.Sprintf("prices.%d.0.", s.products[1].ID)
	client.Get(pricesURL).AssertProp(prop+"pack_price_cents", "100000").AssertProp(prop+"unit_price_cents", "2083")

	guest := s.client.NewBrowser()
	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 3))).AssertRedirect("/c/quote-link")
	if quote := soleQuote(t, s); quote.TotalCents != 300000 {
		t.Fatalf("total = %d, want three packs at 100000", quote.TotalCents)
	}

	// A price per unit replaces the closed one.
	put(s.bulto, map[string]any{"unit_price": "20"}).AssertRedirectBack()
	client.Get(pricesURL).AssertProp(prop+"unit_price_cents", "2000").AssertProp(prop+"pack_price_cents", nil)
}

func TestAdminSearchesProductsByWords(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	controllers := client.Create(factories.Category.Recycle(workspace), func(c *models.Category) { c.Name = "Controladores" })
	for sku, name := range map[string]string{"CON-192": "Consola DMX 192 canales", "CAÑ-01": "Caño corredizo", "PAR-54": "Tacho LED"} {
		client.Create(factories.Product.Recycle(workspace).Recycle(controllers), func(p *models.Product) {
			p.SKU, p.Name, p.Description = sku, name, nil
			if sku == "CON-192" {
				p.CategoryID = &controllers.ID
			} else {
				p.CategoryID = nil
			}
		})
	}
	stranger := client.Create(factories.Product, func(p *models.Product) { p.Name = "Consola DMX ajena" })
	if stranger.WorkspaceID == workspace.ID {
		t.Fatal("the stranger's product landed in this workspace")
	}
	list := client.Create(factories.PriceList.Recycle(workspace))
	for _, page := range []string{base + "/products", fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)} {
		for query, want := range map[string]string{
			"dmx+consolas": "CON-192", "controladores": "CON-192", "cano": "CAÑ-01", "par-5": "PAR-54",
		} {
			client.Get(page+"?q="+query).AssertOK().
				AssertProp("products.data.0.sku", want).AssertPropMissing("products.data.1")
		}
		client.Get(page+"?q=nada").AssertOK().AssertProp("search", "nada").AssertPropMissing("products.data.0")
		last := client.Get(page).AssertProp("search", "")
		if page == base+"/products" {
			// /products ships full rows, so it pins workspace scoping directly.
			// The sku/search assertions above already scope both pages; the
			// prices page ships lean {id,name,sku} rows with no workspace_id.
			last.AssertProp("products.data.2.workspace_id", workspace.ID)
		} else {
			last.AssertPropMissing("products.data.2.workspace_id")
		}
	}
}

func TestPhotosLoadOntoTheirProducts(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(admin.User)
	base := fmt.Sprintf("/admin/%d/photos", workspace.ID)
	product := client.Create(factories.Product.Recycle(workspace))
	foreign := client.Create(factories.Product)
	content, err := os.ReadFile(writeTestPNGUpload(t).path)
	if err != nil {
		t.Fatal(err)
	}
	photo := webtest.File{Field: "image", Name: "foto.png", Content: content}

	client.Get(base).AssertInertia("Admin/Photos").AssertProp("products.0.has_photo", false)
	client.Upload(fmt.Sprintf("%s/%d", base, product.ID), nil, photo).AssertNoContent()
	client.Upload(fmt.Sprintf("%s/%d", base, product.ID), nil, photo).AssertNoContent()
	client.Upload(fmt.Sprintf("%s/%d", base, foreign.ID), nil, photo).AssertNotFound()
	client.Get(base).AssertProp("products.0.has_photo", true).AssertPropMissing("products.1")

	images, err := model.Query[models.ProductImage]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].ProductID != product.ID {
		t.Fatalf("images = %+v, want one cover after loading it twice", images)
	}

	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	client.ActingAs(rep.User).Upload(fmt.Sprintf("%s/%d", base, product.ID), nil, photo).AssertForbidden()
}
