package buyervisit_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/buyervisit"
	"app/database/factories"
	"app/intent"
	"app/internal/phone"
	"app/models"
	"app/offers"
	"app/tests"
)

const (
	repWhatsApp       = "+54 9 11 1234-5678"
	workspaceWhatsApp = "+54 11 4000-0000"
)

var placeBuyer = intent.Buyer{SessionHash: "buyer-session-hash", Unlocked: true}

type placeSetup struct {
	client     *laraveltest.Client
	workspace  models.Workspace
	shown      models.PriceList
	hidden     models.PriceList
	rep        models.WorkspaceMember
	p1         models.Product
	p2         models.Product
	unidad     models.PackagingTier
	caja       models.PackagingTier
	bulto      models.PackagingTier
	link       models.CatalogLink
	hiddenLink models.CatalogLink
}

func newPlaceSetup(t *testing.T) placeSetup {
	t.Helper()
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	defaultPhone := workspaceWhatsApp
	if err := model.Update(ctx, &ws, db.Values{"whatsapp_default": defaultPhone}); err != nil {
		t.Fatal(err)
	}
	ws.WhatsappDefault = &defaultPhone
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	repPhone := repWhatsApp
	if err := model.Update(ctx, &rep, db.Values{"whatsapp_number": repPhone, "active": true}); err != nil {
		t.Fatal(err)
	}
	shown := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Mayorista"
		pl.ShowPrices = true
	})
	hidden := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Sin precios"
		pl.ShowPrices = false
	})
	p1 := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-1"
		p.Name = "Producto 1"
	})
	p2 := client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.SKU = "SKU-2"
		p.Name = "Producto 2"
	})
	tier := func(product models.Product, label string, units, min int64) models.PackagingTier {
		return client.Create(factories.PackagingTier.Recycle(ws).
			For("product", product).State(factories.Units(label, units, min)))
	}
	unidad := tier(p1, "Unidad", 1, 1)
	caja := tier(p1, "Caja x12", 12, 2)
	bulto := tier(p2, "Bulto x48", 48, 1)
	for tierID, cents := range map[int64]int64{unidad.ID: 1000, caja.ID: 150, bulto.ID: 120} {
		if err := model.Create(ctx, &models.PriceListItem{
			WorkspaceID: ws.ID, PriceListID: shown.ID, PackagingTierID: tierID, UnitPriceCents: cents,
		}); err != nil {
			t.Fatal(err)
		}
	}
	link := func(token string, list models.PriceList) models.CatalogLink {
		row := models.CatalogLink{
			WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
			Token: token, Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
		}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	return placeSetup{
		client: client, workspace: ws, shown: shown, hidden: hidden, rep: rep,
		p1: p1, p2: p2, unidad: unidad, caja: caja, bulto: bulto,
		link: link("place-link", shown), hiddenLink: link("place-hidden-link", hidden),
	}
}

func cart(lines ...offers.Line) buyervisit.QuoteInput {
	note := "  Entregar el martes  "
	return buyervisit.QuoteInput{
		BuyerName: "Ferretería Sur", BuyerPhone: "+54 11 5555-0000", BuyerNote: &note, Lines: lines,
	}
}

func (s placeSetup) visit(link models.CatalogLink, list models.PriceList) buyervisit.Visit {
	return buyervisit.New(link, s.workspace, list, placeBuyer)
}

func (s placeSetup) place(t *testing.T, link models.CatalogLink, list models.PriceList, input buyervisit.QuoteInput) buyervisit.Receipt {
	t.Helper()
	receipt, err := s.visit(link, list).PlaceQuote(s.client.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func (s placeSetup) quoteEvents(t *testing.T) []models.CatalogEvent {
	t.Helper()
	rows, err := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("event_type", models.EventQuoteSubmit).
		OrderBy("id").Get(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func waURL(t *testing.T, number, message string) string {
	t.Helper()
	url, err := phone.WhatsAppURL(number, message)
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func TestPlaceQuoteStoresPricedQuoteAndBuildsWhatsAppHandoff(t *testing.T) {
	s := newPlaceSetup(t)
	receipt := s.place(t, s.link, s.shown, cart(
		offers.Line{TierID: s.caja.ID, Packs: 3},
		offers.Line{TierID: s.bulto.ID, Packs: 1},
	))

	if receipt.ID == 0 || receipt.Quote.ID != receipt.ID {
		t.Fatalf("receipt id = %d, quote id = %d", receipt.ID, receipt.Quote.ID)
	}
	quote := receipt.Quote
	if quote.WorkspaceID != s.workspace.ID || quote.CatalogLinkID != s.link.ID || quote.RepMemberID != s.rep.ID {
		t.Fatalf("quote attribution = %+v", quote)
	}
	if quote.Status != models.QuoteNew || quote.Currency != models.ARS || quote.TotalCents != 11160 {
		t.Fatalf("quote = status %s, %s %d", quote.Status, quote.Currency, quote.TotalCents)
	}
	if quote.BuyerName != "Ferretería Sur" || quote.BuyerPhone != "+54 11 5555-0000" ||
		quote.BuyerNote == nil || *quote.BuyerNote != "Entregar el martes" {
		t.Fatalf("buyer = %+v (note %v)", quote, quote.BuyerNote)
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
`, receipt.ID)
	if receipt.Message != message {
		t.Fatalf("message = %q, want %q", receipt.Message, message)
	}
	if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, repWhatsApp, message) {
		t.Fatalf("whatsapp_url = %v, want the rep number URL", receipt.WhatsAppURL)
	}

	events := s.quoteEvents(t)
	if len(events) != 2 {
		t.Fatalf("quote_submit events = %+v, want one per product", events)
	}
	for i, productID := range []int64{s.p1.ID, s.p2.ID} {
		event := events[i]
		if event.ProductID == nil || *event.ProductID != productID ||
			event.SessionHash != placeBuyer.SessionHash ||
			event.Metadata.V["quote_id"] != fmt.Sprint(receipt.ID) {
			t.Fatalf("event %d = %+v", i, event)
		}
	}
}

func TestPlaceQuoteRecordsOneEventPerDistinctProduct(t *testing.T) {
	s := newPlaceSetup(t)
	receipt := s.place(t, s.link, s.shown, cart(
		offers.Line{TierID: s.unidad.ID, Packs: 1},
		offers.Line{TierID: s.caja.ID, Packs: 2},
		offers.Line{TierID: s.bulto.ID, Packs: 1},
	))

	events := s.quoteEvents(t)
	if len(events) != 2 {
		t.Fatalf("quote_submit events = %+v, want one per distinct product", events)
	}
	if events[0].ProductID == nil || *events[0].ProductID != s.p1.ID ||
		events[1].ProductID == nil || *events[1].ProductID != s.p2.ID {
		t.Fatalf("event products = %+v", events)
	}
	for _, event := range events {
		if event.Metadata.V["quote_id"] != fmt.Sprint(receipt.ID) {
			t.Fatalf("event quote_id = %q, want %d", event.Metadata.V["quote_id"], receipt.ID)
		}
	}
}

func TestPlaceQuoteHiddenPricesStoreNoAmounts(t *testing.T) {
	s := newPlaceSetup(t)
	input := cart(offers.Line{TierID: s.caja.ID, Packs: 2})
	input.BuyerNote = nil
	receipt := s.place(t, s.hiddenLink, s.hidden, input)

	quote := receipt.Quote
	if quote.TotalCents != 0 || quote.BuyerNote != nil || quote.Currency != models.ARS {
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
`, receipt.ID)
	if receipt.Message != message {
		t.Fatalf("message = %q, want %q", receipt.Message, message)
	}
	if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, repWhatsApp, message) {
		t.Fatalf("whatsapp_url = %v, want the rep number URL", receipt.WhatsAppURL)
	}
}

func TestPlaceQuoteBelowMOQReturnsOffersErrorAndStoresNothing(t *testing.T) {
	s := newPlaceSetup(t)
	_, err := s.visit(s.link, s.shown).PlaceQuote(
		s.client.Context(), cart(offers.Line{TierID: s.caja.ID, Packs: 1}))
	if err == nil {
		t.Fatal("PlaceQuote succeeded below the MOQ, want ErrBelowMOQ")
	}
	if !errors.Is(err, offers.ErrBelowMOQ) {
		t.Fatalf("err = %v, want ErrBelowMOQ", err)
	}
	var lineErr *offers.Error
	if !errors.As(err, &lineErr) || lineErr.Index != 0 {
		t.Fatalf("err = %T %v, want *offers.Error at index 0", err, err)
	}
	s.client.AssertDatabaseCount("quote_requests", 0)
	s.client.AssertDatabaseCount("catalog_events", 0)
}

func TestPlaceQuotePhoneFallbackOrder(t *testing.T) {
	place := func(t *testing.T, s placeSetup) buyervisit.Receipt {
		t.Helper()
		return s.place(t, s.link, s.shown, cart(offers.Line{TierID: s.bulto.ID, Packs: 1}))
	}
	updateRep := func(t *testing.T, s placeSetup, values db.Values) {
		t.Helper()
		if err := model.Update(s.client.Context(), &s.rep, values); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("active owner number wins over workspace default", func(t *testing.T) {
		s := newPlaceSetup(t)
		receipt := place(t, s)
		if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, repWhatsApp, receipt.Message) {
			t.Fatalf("whatsapp_url = %v, want the owner number URL", receipt.WhatsAppURL)
		}
	})

	t.Run("inactive owner falls back to workspace default", func(t *testing.T) {
		s := newPlaceSetup(t)
		updateRep(t, s, db.Values{"active": false})
		receipt := place(t, s)
		if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, workspaceWhatsApp, receipt.Message) {
			t.Fatalf("whatsapp_url = %v, want the workspace number URL", receipt.WhatsAppURL)
		}
	})

	t.Run("unusable owner number falls back to workspace default", func(t *testing.T) {
		s := newPlaceSetup(t)
		updateRep(t, s, db.Values{"whatsapp_number": "sin numero"})
		receipt := place(t, s)
		if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, workspaceWhatsApp, receipt.Message) {
			t.Fatalf("whatsapp_url = %v, want the workspace number URL", receipt.WhatsAppURL)
		}
	})

	t.Run("no reachable number stores the quote without a URL", func(t *testing.T) {
		s := newPlaceSetup(t)
		updateRep(t, s, db.Values{"active": false})
		s.workspace.WhatsappDefault = nil
		receipt := place(t, s)
		if receipt.WhatsAppURL != nil {
			t.Fatalf("whatsapp_url = %v, want nil", *receipt.WhatsAppURL)
		}
		if receipt.Message == "" {
			t.Fatal("message is empty, want the order message still built")
		}
		s.client.AssertDatabaseCount("quote_requests", 1)
	})

	t.Run("preloaded owner avoids DB lookup and nil owner falls back to DB", func(t *testing.T) {
		s := newPlaceSetup(t)
		ctx := s.client.Context()
		s.workspace.WhatsappDefault = nil

		// Preloaded active owner is used directly without querying DB:
		// update DB to inactive after preloading to prove handoffPhone reads
		// the preloaded struct rather than hitting workspace_members.
		visit, err := buyervisit.ResolveContext(ctx, s.link.Token, placeBuyer)
		if err != nil {
			t.Fatal(err)
		}
		if visit.Link.CreatedByMember == nil {
			t.Fatal("ResolveContext should populate Link.CreatedByMember")
		}
		visit.Workspace.WhatsappDefault = nil
		updateRep(t, s, db.Values{"active": false})

		required, err := visit.PhoneRequired(ctx)
		if err != nil || required {
			t.Fatalf("preloaded PhoneRequired = (%v, %v), want (false, nil)", required, err)
		}
		receipt, err := visit.PlaceQuote(ctx, cart(offers.Line{TierID: s.bulto.ID, Packs: 1}))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.WhatsAppURL == nil || *receipt.WhatsAppURL != waURL(t, repWhatsApp, receipt.Message) {
			t.Fatalf("preloaded whatsapp_url = %v, want preloaded rep number URL", receipt.WhatsAppURL)
		}

		// When CreatedByMember is nil (buyervisit.New), handoffPhone falls back
		// to the DB row (now inactive) and sees no reachable number.
		nilOwnerVisit := s.visit(s.link, s.shown)
		if nilOwnerVisit.Link.CreatedByMember != nil {
			t.Fatal("buyervisit.New test link unexpectedly has CreatedByMember")
		}
		required, err = nilOwnerVisit.PhoneRequired(ctx)
		if err != nil || !required {
			t.Fatalf("nil-owner PhoneRequired = (%v, %v), want (true, nil)", required, err)
		}
		receipt, err = nilOwnerVisit.PlaceQuote(ctx, cart(offers.Line{TierID: s.bulto.ID, Packs: 1}))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.WhatsAppURL != nil {
			t.Fatalf("nil-owner whatsapp_url = %v, want nil after DB fallback", *receipt.WhatsAppURL)
		}
	})
}

func TestPlaceQuoteConcurrentWithPriceUpdateReadsConsistentSnapshots(t *testing.T) {
	s := newPlaceSetup(t)
	admin := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace).State(factories.Admin))

	const (
		placers      = 8
		placesEach   = 25
		flips        = 30
		oldTotal     = 4600
		newTotal     = 9200
		oldUnitCents = 1000
		oldCajaCents = 150
		newUnitCents = 2000
		newCajaCents = 300
	)
	input := cart(
		offers.Line{TierID: s.unidad.ID, Packs: 1},
		offers.Line{TierID: s.caja.ID, Packs: 2},
	)

	type outcome struct {
		total     int64
		unitCents int64
		cajaCents int64
	}
	outcomes := make(chan outcome, placers*placesEach)
	errs := make(chan error, placers*placesEach+flips)
	start := make(chan struct{})
	var wg sync.WaitGroup
	ctx := s.client.Context()

	// The test client wraps every query in one transaction, so each
	// goroutine runs on its own db.Concurrent branch and the helpers
	// interleave statement by statement instead of tripping the
	// open-savepoint guard.
	setPrices := func(gctx context.Context, unitCents, cajaCents int64) error {
		return models.WithWorkspaceAdminByMemberID(gctx, admin.ID, s.workspace.ID,
			func(tx context.Context, _ models.WorkspaceMember) error {
				if _, err := model.Query[models.PriceListItem]().
					WhereEq("workspace_id", s.workspace.ID).
					WhereEq("price_list_id", s.shown.ID).
					WhereEq("packaging_tier_id", s.unidad.ID).
					Update(tx, db.Values{"unit_price_cents": unitCents}); err != nil {
					return err
				}
				_, err := model.Query[models.PriceListItem]().
					WhereEq("workspace_id", s.workspace.ID).
					WhereEq("price_list_id", s.shown.ID).
					WhereEq("packaging_tier_id", s.caja.ID).
					Update(tx, db.Values{"unit_price_cents": cajaCents})
				return err
			})
	}

	for range placers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			gctx := db.Concurrent(ctx)
			visit := s.visit(s.link, s.shown)
			for range placesEach {
				receipt, err := visit.PlaceQuote(gctx, input)
				if err != nil {
					errs <- err
					continue
				}
				items := receipt.Quote.Items.V
				if len(items) != 2 {
					errs <- fmt.Errorf("quote %d items = %d, want 2", receipt.ID, len(items))
					continue
				}
				outcomes <- outcome{
					total:     receipt.Quote.TotalCents,
					unitCents: items[0].UnitPriceCents,
					cajaCents: items[1].UnitPriceCents,
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		gctx := db.Concurrent(ctx)
		for i := range flips {
			var err error
			if i%2 == 0 {
				err = setPrices(gctx, newUnitCents, newCajaCents)
			} else {
				err = setPrices(gctx, oldUnitCents, oldCajaCents)
			}
			if err != nil {
				errs <- err
			}
			time.Sleep(time.Millisecond)
		}
	}()
	close(start)
	wg.Wait()
	close(outcomes)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent place/update failed: %v", err)
	}
	count := 0
	for got := range outcomes {
		count++
		switch {
		case got.total == oldTotal && got.unitCents == oldUnitCents && got.cajaCents == oldCajaCents:
		case got.total == newTotal && got.unitCents == newUnitCents && got.cajaCents == newCajaCents:
		default:
			t.Fatalf("torn quote snapshot: total %d, unidad %d, caja %d, want one whole price pair (%d/%d/%d or %d/%d/%d)",
				got.total, got.unitCents, got.cajaCents,
				oldTotal, oldUnitCents, oldCajaCents, newTotal, newUnitCents, newCajaCents)
		}
	}
	if count != placers*placesEach {
		t.Fatalf("placed %d quotes, want %d", count, placers*placesEach)
	}
	s.client.AssertDatabaseCount("quote_requests", placers*placesEach)
}

func (s placeSetup) createLink(t *testing.T, token string, mutate func(*models.CatalogLink)) models.CatalogLink {
	t.Helper()
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.rep.ID, PriceListID: s.shown.ID,
		Token: token, Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
	}
	if mutate != nil {
		mutate(&link)
	}
	if err := model.Create(s.client.Context(), &link); err != nil {
		t.Fatal(err)
	}
	return link
}

var visitBuyer = intent.Buyer{SessionHash: "visit-session-hash", Unlocked: true}

func TestResolveContextUnavailableTokensAnswerNotFound(t *testing.T) {
	s := newPlaceSetup(t)
	ctx := s.client.Context()
	open := s.createLink(t, "visit-open", nil)
	past := time.Now().Add(-time.Hour)
	s.createLink(t, "visit-expired", func(link *models.CatalogLink) { link.ExpiresAt = &past })
	s.createLink(t, "visit-inactive", func(link *models.CatalogLink) { link.Active = false })

	visit, err := buyervisit.ResolveContext(ctx, open.Token, visitBuyer)
	if err != nil {
		t.Fatal(err)
	}
	if visit.Link.ID != open.ID || visit.Workspace.ID != s.workspace.ID ||
		visit.PriceList.ID != s.shown.ID || visit.Buyer.SessionHash != visitBuyer.SessionHash {
		t.Fatalf("visit = link %d workspace %d list %d buyer %+v", visit.Link.ID, visit.Workspace.ID, visit.PriceList.ID, visit.Buyer)
	}
	for _, token := range []string{"visit-expired", "visit-inactive", "visit-no-such"} {
		if _, err := buyervisit.ResolveContext(ctx, token, visitBuyer); !errors.Is(err, buyervisit.ErrNotFound) {
			t.Fatalf("token %q err = %v, want ErrNotFound", token, err)
		}
	}
}

func TestPageLockedVisitCarriesNothingAndUnlockedCarriesCatalog(t *testing.T) {
	s := newPlaceSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	link := s.createLink(t, "visit-locked", func(link *models.CatalogLink) { link.PinHash = &pinHash })
	category := s.client.Create(factories.Category.Recycle(s.workspace))
	if err := model.Update(ctx, &s.p1, db.Values{"category_id": category.ID}); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.p2.ID, StoragePath: "products/p2.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	locked := buyervisit.New(link, s.workspace, s.shown, intent.Buyer{SessionHash: "s1"})
	if !locked.Locked() || !locked.HasPIN() {
		t.Fatal("PIN link with an unproven buyer must be locked")
	}
	page, err := locked.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Locked || page.Products != nil || page.Categories != nil || page.CoverImage != "" {
		t.Fatalf("locked page = %+v, want locked with no catalog data", page)
	}
	if err := locked.RequireUnlocked(); !errors.Is(err, buyervisit.ErrLocked) {
		t.Fatalf("RequireUnlocked err = %v, want ErrLocked", err)
	}

	open := buyervisit.New(link, s.workspace, s.shown, visitBuyer)
	page, err = open.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if page.Locked || len(page.Products) != 2 {
		t.Fatalf("page = locked %v, %d products, want unlocked with both", page.Locked, len(page.Products))
	}
	if len(page.Categories) != 1 || page.Categories[0].ID != category.ID || page.Categories[0].Name != category.Name {
		t.Fatalf("categories = %+v, want only the offered product's category", page.Categories)
	}
	if !strings.Contains(page.CoverImage, "products/p2.jpg") {
		t.Fatalf("cover image = %q, want p2's thumbnail", page.CoverImage)
	}
}

func TestCheckPINAcceptsOnlyTheLinkPIN(t *testing.T) {
	s := newPlaceSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	link := s.createLink(t, "visit-pin", func(link *models.CatalogLink) { link.PinHash = &pinHash })
	visit := buyervisit.New(link, s.workspace, s.shown, intent.Buyer{})
	if err := visit.CheckPIN("2468"); err != nil {
		t.Fatalf("correct PIN err = %v, want nil", err)
	}
	if err := visit.CheckPIN("0000"); !errors.Is(err, buyervisit.ErrWrongPIN) {
		t.Fatalf("wrong PIN err = %v, want ErrWrongPIN", err)
	}
	if s.visit(s.link, s.shown).HasPIN() {
		t.Fatal("open link must not report a PIN")
	}
}

func TestRecordEventEnforcesLockAndOfferedProducts(t *testing.T) {
	s := newPlaceSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	pinned := s.createLink(t, "visit-events-locked", func(link *models.CatalogLink) { link.PinHash = &pinHash })
	locked := buyervisit.New(pinned, s.workspace, s.shown, intent.Buyer{SessionHash: "lock-sess"})
	p1 := s.p1.ID
	if err := locked.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventProductView, ProductID: &p1}); !errors.Is(err, buyervisit.ErrLocked) {
		t.Fatalf("locked product_view err = %v, want ErrLocked", err)
	}
	if err := locked.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventLinkOpen}); err != nil {
		t.Fatalf("locked link_open err = %v, want nil", err)
	}
	if _, err := locked.PlaceQuote(ctx, cart(offers.Line{TierID: s.unidad.ID, Packs: 1})); !errors.Is(err, buyervisit.ErrLocked) {
		t.Fatalf("locked PlaceQuote err = %v, want ErrLocked", err)
	}
	s.client.AssertDatabaseCount("quote_requests", 0)

	open := s.visit(s.link, s.shown)
	if err := open.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventQuoteSubmit}); !errors.Is(err, buyervisit.ErrQuoteSubmitBeacon) {
		t.Fatalf("quote_submit beacon err = %v, want ErrQuoteSubmitBeacon", err)
	}
	if err := open.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventProductView}); !errors.Is(err, buyervisit.ErrMissingProduct) {
		t.Fatalf("product_view without product err = %v, want ErrMissingProduct", err)
	}
	foreign := s.client.Create(factories.Product)
	if err := open.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventProductView, ProductID: &foreign.ID}); !errors.Is(err, buyervisit.ErrProductNotOffered) {
		t.Fatalf("foreign product_view err = %v, want ErrProductNotOffered", err)
	}
	if err := open.RecordEvent(ctx, buyervisit.EventInput{Type: models.EventProductView, ProductID: &p1}); err != nil {
		t.Fatalf("offered product_view err = %v, want nil", err)
	}
	if rows := s.quoteEvents(t); len(rows) != 0 {
		t.Fatalf("quote_submit rows = %+v, want none from beacons", rows)
	}
}
