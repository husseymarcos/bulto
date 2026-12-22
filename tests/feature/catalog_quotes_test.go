package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/database/factories"
	"app/internal/phone"
	"app/models"
)

const repWhatsApp = "+54 9 11 1234-5678"

type quoteSetup struct {
	linksSetup
	link  models.CatalogLink
	caja  models.PackagingTier
	bulto models.PackagingTier
}

// newQuoteSetup prices two products on the rep's full link: SKU-1 sells in
// boxes of 12 (min 2 boxes) at $1,50 per unit, SKU-2 in cartons of 48 at
// $1,20 per unit.
func newQuoteSetup(t *testing.T) quoteSetup {
	t.Helper()
	s := newLinksSetup(t)
	ctx := s.client.Context()
	if err := model.Update(ctx, &s.rep, db.Values{"whatsapp_number": repWhatsApp}); err != nil {
		t.Fatal(err)
	}
	caja := s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", s.products[0]).State(factories.Units("Caja x12", 12, 2)))
	bulto := s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", s.products[1]).State(factories.Units("Bulto x48", 48, 1)))
	for tierID, cents := range map[int64]int64{caja.ID: 150, bulto.ID: 120} {
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: s.workspace.ID, PriceListID: s.list.ID, PackagingTierID: tierID, UnitPriceCents: cents,
		}); err != nil {
			t.Fatal(err)
		}
	}
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "quote-link" })
	return quoteSetup{linksSetup: s, link: link, caja: caja, bulto: bulto}
}

func (s quoteSetup) order(items ...map[string]any) map[string]any {
	return map[string]any{
		"buyer_name": "Ferretería Sur", "buyer_phone": "+54 11 5555-0000",
		"buyer_note": "Entregar el martes", "items": items,
	}
}

func line(tier models.PackagingTier, packs int64) map[string]any {
	return map[string]any{"tier_id": tier.ID, "packs": packs}
}

func soleQuote(t *testing.T, s quoteSetup) models.QuoteRequest {
	t.Helper()
	quote, err := model.Query[models.QuoteRequest]().WhereEq("workspace_id", s.workspace.ID).Sole(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return quote
}

func waURL(t *testing.T, number, message string) string {
	t.Helper()
	url, err := phone.WhatsAppURL(number, message)
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func TestBuyerQuoteIsPricedOnServerAttributedToLinkOwnerAndOpensWhatsApp(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()

	// The browser sends only tiers and pack counts; prices come from the link's list.
	submitted := guest.PostJSON("/c/quote-link/quotes", s.order(line(s.caja, 3), line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")

	quote := soleQuote(t, s)
	if quote.RepMemberID != s.rep.ID || quote.CatalogLinkID != s.link.ID || quote.WorkspaceID != s.workspace.ID {
		t.Fatalf("quote attribution = %+v", quote)
	}
	if quote.Status != models.QuoteNew || quote.Currency != models.ARS || quote.TotalCents != 11160 {
		t.Fatalf("quote = status %s, %s %d", quote.Status, quote.Currency, quote.TotalCents)
	}
	if quote.BuyerName != "Ferretería Sur" || quote.BuyerPhone != "5491155550000" ||
		quote.BuyerNote == nil || *quote.BuyerNote != "Entregar el martes" {
		t.Fatalf("buyer = %+v", quote)
	}
	items := quote.Items.V
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if got := items[0]; got.SKU != "SKU-1" || got.TierLabel != "Caja x12" || got.Packs != 3 ||
		got.UnitsPerPack != 12 || got.UnitPriceCents != 150 || got.LineTotalCents != 5400 || got.PricesHidden {
		t.Fatalf("first item = %+v", got)
	}
	if got := items[1]; got.SKU != "SKU-2" || got.Packs != 1 || got.LineTotalCents != 5760 {
		t.Fatalf("second item = %+v", got)
	}

	message := fmt.Sprintf(`*Nuevo pedido* de Ferretería Sur
Ref: Pedido #%d · Catálogo Sur

1. *SKU-1* · Producto 1
   3 × Caja x12 = 36 u.
   $ 1,50 c/u · Subtotal: $ 54,00

2. *SKU-2* · Producto 2
   1 × Bulto x48 = 48 u.
   $ 1,20 c/u · Subtotal: $ 57,60

Total unidades: 84
*Total: $ 111,60*

Nota: Entregar el martes
`, quote.ID)
	submitted.AssertInertia("Catalog/Show").
		AssertFlash("quote.id", quote.ID).
		AssertFlash("quote.whatsapp_url", waURL(t, repWhatsApp, message))
}

func TestHiddenPriceQuoteKeepsPricesOutOfRecordAndMessage(t *testing.T) {
	s := newQuoteSetup(t)
	noPrices := s.client.Create(factories.PriceList.Recycle(s.workspace), func(pl *models.PriceList) {
		pl.Name = "Sin precios"
		pl.ShowPrices = false
	})
	link := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "hidden-link"
		link.PriceListID = noPrices.ID
	})
	guest := s.client.NewBrowser()
	guest.Get("/c/hidden-link").AssertOK().
		AssertProp("show_prices", false).
		AssertProp("products.0.tiers.0.hidden", true).
		AssertProp("products.0.tiers.0.unit_price_cents", nil)

	order := s.order(line(s.caja, 2))
	order["buyer_note"] = nil
	submitted := guest.PostJSON("/c/hidden-link/quotes", order).AssertRedirect("/c/hidden-link")

	quote := soleQuote(t, s)
	if quote.CatalogLinkID != link.ID || quote.RepMemberID != s.rep.ID || quote.TotalCents != 0 || quote.BuyerNote != nil {
		t.Fatalf("quote = %+v", quote)
	}
	if item := quote.Items.V[0]; !item.PricesHidden || item.UnitPriceCents != 0 || item.LineTotalCents != 0 || item.Packs != 2 {
		t.Fatalf("hidden item = %+v", item)
	}
	message := fmt.Sprintf(`*Nuevo pedido* de Ferretería Sur
Ref: Pedido #%d · Catálogo Sur

1. *SKU-1* · Producto 1
   2 × Caja x12 = 24 u.
   Precio: a cotizar

Total unidades: 24
*Total: A cotizar*
`, quote.ID)
	submitted.AssertFlash("quote.whatsapp_url", waURL(t, repWhatsApp, message))
}

func TestQuoteRejectsCartsTheLinkDoesNotOffer(t *testing.T) {
	s := newQuoteSetup(t)
	ctx := s.client.Context()
	guest := s.client.NewBrowser()

	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.caja, 1))).
		AssertUnprocessable().AssertInvalid("items.0.packs")
	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.caja, 2), line(s.caja, 3))).
		AssertUnprocessable().AssertInvalid("items")
	guest.PostJSON("/c/quote-link/quotes", s.order()).
		AssertUnprocessable().AssertInvalid("items")

	unpriced := s.client.Create(factories.PackagingTier.Recycle(s.workspace).For("product", s.products[2]))
	guest.PostJSON("/c/quote-link/quotes", s.order(line(unpriced, 1))).
		AssertUnprocessable().AssertInvalid("items.0.tier_id")

	foreign := s.client.Create(factories.PackagingTier)
	guest.PostJSON("/c/quote-link/quotes", s.order(line(foreign, 1))).
		AssertUnprocessable().AssertInvalid("items.0.tier_id")

	curated := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "curated-link"
		link.Scope = models.ScopeCurated
	})
	if err := model.Create(ctx, &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: curated.ID, ProductID: s.products[1].ID,
	}); err != nil {
		t.Fatal(err)
	}
	guest.PostJSON("/c/curated-link/quotes", s.order(line(s.caja, 2))).
		AssertUnprocessable().AssertInvalid("items.0.tier_id")

	soldOut := s.client.Create(factories.PackagingTier.Recycle(s.workspace).For("product", s.products[3]))
	if err := model.Update(ctx, &s.products[3], db.Values{"stock_status": models.OutOfStock}); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: s.workspace.ID, PriceListID: s.list.ID, PackagingTierID: soldOut.ID, UnitPriceCents: 100,
	}); err != nil {
		t.Fatal(err)
	}
	guest.PostJSON("/c/quote-link/quotes", s.order(line(soldOut, 1))).
		AssertUnprocessable().AssertInvalid("items.0.tier_id")

	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "locked-link"
		link.PinHash = &pinHash
	})
	guest.PostJSON("/c/locked-link/quotes", s.order(line(s.caja, 2))).AssertForbidden()

	past := time.Now().Add(-time.Hour)
	s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "expired-link"
		link.ExpiresAt = &past
	})
	guest.PostJSON("/c/expired-link/quotes", s.order(line(s.caja, 2))).AssertNotFound()

	s.client.AssertDatabaseCount("quote_requests", 0)
}

func TestQuoteFallsBackToWorkspaceWhatsAppWhenOwnerCannotTakeIt(t *testing.T) {
	s := newQuoteSetup(t)
	ctx := s.client.Context()
	workspaceWhatsApp := "+54 11 4000-0000"
	if err := model.Update(ctx, &s.rep, db.Values{"active": false}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &s.workspace, db.Values{"whatsapp_default": workspaceWhatsApp}); err != nil {
		t.Fatal(err)
	}
	guest := s.client.NewBrowser()
	submitted := guest.PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")
	if whatsappURL := submitted.Flash[string]("quote.whatsapp_url"); !strings.HasPrefix(whatsappURL, "https://wa.me/5491140000000?text=") {
		t.Fatalf("whatsapp_url = %q, want the workspace number fallback", whatsappURL)
	}

	if err := model.Update(ctx, &s.workspace, db.Values{"whatsapp_default": nil}); err != nil {
		t.Fatal(err)
	}
	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 1))).
		AssertRedirect("/c/quote-link").
		AssertFlash("quote.whatsapp_url", nil)

	quotes, err := model.Query[models.QuoteRequest]().WhereEq("rep_member_id", s.rep.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if quotes != 2 {
		t.Fatalf("quotes attributed to the link owner = %d, want 2", quotes)
	}
}

func TestBuyerQuoteNeedsAPhoneOnlyWhenNoWhatsAppTakesIt(t *testing.T) {
	s := newQuoteSetup(t)
	ctx := s.client.Context()
	guest := s.client.NewBrowser()
	anonymous := map[string]any{"buyer_name": " ", "items": []map[string]any{line(s.bulto, 1)}}
	label := "Kiosco Pepe"
	if err := model.Update(ctx, &s.link, db.Values{"client_label": label}); err != nil {
		t.Fatal(err)
	}

	guest.Get("/c/quote-link").AssertProp("phone_required", false)
	guest.PostJSON("/c/quote-link/quotes", anonymous).AssertRedirect("/c/quote-link")
	if quote := soleQuote(t, s); quote.BuyerName != "" || quote.BuyerPhone != "" {
		t.Fatalf("buyer = %q, %q, want both empty", quote.BuyerName, quote.BuyerPhone)
	}
	rep := s.repClient()
	rep.Get(s.base+"/quotes").
		AssertProp("quotes.data.0.buyer_label", label).
		AssertProp("quotes.data.0.buyer_whatsapp_url", "")
	rep.Get(s.base).AssertProp("selling.new_quotes.0.buyer_label", label)

	if err := model.Update(ctx, &s.rep, db.Values{"whatsapp_number": nil}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &s.workspace, db.Values{"whatsapp_default": nil}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/quote-link").AssertProp("phone_required", true)
	guest.PostJSON("/c/quote-link/quotes", anonymous).
		AssertUnprocessable().AssertInvalid("buyer_phone")
	s.client.AssertDatabaseCount("quote_requests", 1)
}

func TestBuyerQuotePhoneIsCanonicalizedForAdminWhatsAppLink(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()

	order := s.order(line(s.bulto, 1))
	order["buyer_phone"] = "11 5555-0142"
	guest.PostJSON("/c/quote-link/quotes", order).AssertRedirect("/c/quote-link")

	quote := soleQuote(t, s)
	if quote.BuyerPhone != "5491155550142" {
		t.Fatalf("stored buyer_phone = %q, want 5491155550142", quote.BuyerPhone)
	}

	s.client.ActingAs(s.admin.User).Get(s.base+"/quotes").AssertInertia("Admin/Quotes").
		AssertProp("quotes.data.0.buyer_phone", "5491155550142").
		AssertProp("quotes.data.0.buyer_whatsapp_url", "https://wa.me/5491155550142").
		AssertProp("quotes.data.0.buyer_phone_display", "+54 9 11 5555 0142")

	bad := s.order(line(s.bulto, 1))
	bad["buyer_phone"] = "llamarme"
	guest.PostJSON("/c/quote-link/quotes", bad).
		AssertUnprocessable().AssertInvalid("buyer_phone")
	s.client.AssertDatabaseCount("quote_requests", 1)
}

func TestQuoteInboxScopesRepsUpdatesStatusAndFilters(t *testing.T) {
	s := newQuoteSetup(t)
	ctx := s.client.Context()
	inbox := s.base + "/quotes"

	s.client.NewBrowser().PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")
	quote := soleQuote(t, s)

	rep := s.repClient()
	rep.Get(inbox).AssertInertia("Admin/Quotes").
		AssertProp("member_role", "rep").
		AssertProp("quotes.data.0.id", quote.ID).
		AssertProp("quotes.data.0.buyer_name", "Ferretería Sur").
		AssertProp("quotes.data.0.status", "new").
		AssertProp("quotes.data.0.catalog_link.title", "Catálogo Sur")

	s.client.ActingAs(s.admin.User).Get(inbox).AssertInertia("Admin/Quotes").
		AssertProp("member_role", "admin").
		AssertProp("quotes.data.0.id", quote.ID)

	otherRep := s.client.ActingAs(s.otherRep.User)
	otherRep.Get(inbox).AssertInertia("Admin/Quotes").AssertPropMissing("quotes.data.0")
	otherRep.PutJSON(fmt.Sprintf("%s/%d", inbox, quote.ID), map[string]any{"status": "contacted"}).
		AssertNotFound()

	s.client.NewBrowser().Get(inbox).AssertRedirect("/login")

	update := fmt.Sprintf("%s/%d", inbox, quote.ID)
	rep.Get(inbox).AssertOK()
	rep.PutJSON(update, map[string]any{"status": "bogus"}).
		AssertUnprocessable().AssertInvalid("status")
	for _, status := range []models.QuoteStatus{models.QuoteContacted, models.QuoteClosed} {
		rep.PutJSON(update, map[string]any{"status": string(status)}).
			AssertRedirect(inbox)
		updated, err := model.Find[models.QuoteRequest](ctx, quote.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Status != status {
			t.Fatalf("status = %s, want %s", updated.Status, status)
		}
	}

	rep.Get(inbox+"?status=closed").AssertInertia("Admin/Quotes").
		AssertProp("filter", "closed").
		AssertProp("quotes.data.0.id", quote.ID)
	rep.Get(inbox + "?status=new").AssertPropMissing("quotes.data.0")
}
