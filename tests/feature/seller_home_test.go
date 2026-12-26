package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
)

func TestRepHomeOpensWithTheirLinksAndNewQuotes(t *testing.T) {
	s := newLinksSetup(t)
	now := time.Now()
	past := now.Add(-time.Hour)
	var mine models.CatalogLink
	for i := range 4 {
		mine = s.createLink(t, func(link *models.CatalogLink) {
			link.Token = fmt.Sprintf("mine-%d", i)
			link.Title = fmt.Sprintf("Mío %d", i)
			link.CreatedAt = now.Add(time.Duration(i-10) * time.Minute)
		})
	}
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "revoked"; link.Active = false })
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "expired"; link.ExpiresAt = &past })
	other := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "other"
		link.CreatedByMemberID = s.otherRep.ID
	})
	quote := func(link models.CatalogLink, buyer string, status models.QuoteStatus, at time.Time) {
		s.client.Create(factories.QuoteRequest, func(q *models.QuoteRequest) {
			q.CatalogLink = &link
			q.CatalogLinkID = link.ID
			q.BuyerName = buyer
			q.Status = status
			q.CreatedAt = at
		})
	}
	for i := range 4 {
		quote(mine, fmt.Sprintf("Comprador %d", i), models.QuoteNew, now.Add(time.Duration(i-10)*time.Minute))
	}
	quote(mine, "Ya cerrado", models.QuoteClosed, now)
	quote(other, "Ajeno", models.QuoteNew, now)

	s.repClient().Get(s.base).AssertOK().
		AssertProp("selling.links.0.token", "mine-3").
		AssertProp("selling.links.2.token", "mine-1").
		AssertProp("new_quotes", 4).
		AssertProp("selling.new_quotes.0.buyer_label", "Comprador 3").
		AssertProp("selling.new_quotes.0.link_title", "Mío 3").
		AssertProp("selling.new_quotes.2.buyer_label", "Comprador 1").
		AssertPropMissing("selling.links.3").
		AssertPropMissing("selling.new_quotes.3")

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertPropMissing("selling")
}

func TestPriceBookShowsRepsActiveProductsPricedByTheChosenList(t *testing.T) {
	s := newLinksSetup(t)
	product := s.products[0]
	unit := s.client.Create(factories.PackagingTier.For("product", product).State(factories.Units("Unidad", 1, 1)))
	box := s.client.Create(factories.PackagingTier.For("product", product).State(factories.Units("Caja x12", 12, 1)))
	second := s.client.Create(factories.PriceList.Recycle(s.workspace), func(list *models.PriceList) {
		list.Name = "Revendedores"
	})
	price := func(list models.PriceList, tier models.PackagingTier, cents int64) {
		s.client.Create(factories.PriceListItem.For("price_list", list).For("packaging_tier", tier),
			func(item *models.PriceListItem) { item.UnitPriceCents = cents })
	}
	price(s.list, unit, 1_000)
	price(s.list, box, 900)
	price(second, unit, 1_500)
	hidden := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.Name = "Producto inactivo"
		p.Active = false
	})
	url := s.base + "/price-book"

	get := func(query string) *webtest.Response {
		return s.repClient().Get(url+query).AssertOK().AssertInertia("Admin/PriceBook").
			AssertProp("products.data.0.sku", product.SKU).
			AssertProp("products.data.0.tiers.0.id", unit.ID)
	}
	mayorista := get(fmt.Sprintf("?price_list_id=%d", s.list.ID)).
		AssertProp("list.id", s.list.ID).
		AssertProp("products.data.0.tiers.0.unit_price_cents", "1000").
		AssertProp("products.data.0.tiers.1.id", box.ID).
		AssertProp("products.data.0.tiers.1.unit_price_cents", "900").
		AssertPropMissing(fmt.Sprintf("products.data.%d", len(s.products)))
	if strings.Contains(mayorista.Body, hidden.Name) {
		t.Error("price book lists the inactive product")
	}
	get(fmt.Sprintf("?price_list_id=%d", second.ID)).
		AssertProp("list.id", second.ID).
		AssertProp("products.data.0.tiers.0.unit_price_cents", "1500").
		AssertPropMissing("products.data.0.tiers.1")

	if err := model.Update(s.client.Context(), &second, db.Values{"is_default": true}); err != nil {
		t.Fatal(err)
	}
	get("").AssertProp("list.id", second.ID)

	foreign := s.client.Create(factories.PriceList)
	s.repClient().Get(fmt.Sprintf("%s?price_list_id=%d", url, foreign.ID)).AssertNotFound()
}
