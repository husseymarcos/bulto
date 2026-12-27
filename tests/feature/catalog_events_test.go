package feature_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

func countEvents(t *testing.T, s linksSetup, eventType models.EventType) []models.CatalogEvent {
	t.Helper()
	return countEventsIn(t, s.client.Context(), s.workspace.ID, eventType)
}

func countEventsIn(t *testing.T, ctx context.Context, workspaceID int64, eventType models.EventType) []models.CatalogEvent {
	t.Helper()
	rows, err := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("event_type", eventType).
		OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func beacon(eventType string, extra map[string]any) map[string]any {
	payload := map[string]any{"event_type": eventType}
	for key, value := range extra {
		payload[key] = value
	}
	return payload
}

func TestBeaconLinkOpenIsDeduplicatedPerBuyerSession(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "events-link" })

	guest := s.client.NewBrowser()
	guest.Get("/c/events-link").AssertOK()
	guest.PostJSON("/c/events-link/events", beacon("link_open", nil)).AssertNoContent()
	guest.PostJSON("/c/events-link/events", beacon("link_open", nil)).AssertNoContent()

	rows := countEvents(t, s, models.EventLinkOpen)
	if len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1 deduplicated row", len(rows))
	}
	if len(rows[0].SessionHash) != 64 {
		t.Fatalf("stored session hash = %q, want a 64-char hash", rows[0].SessionHash)
	}

	other := s.client.NewBrowser()
	other.Get("/c/events-link").AssertOK()
	other.PostJSON("/c/events-link/events", beacon("link_open", nil)).AssertNoContent()

	rows = countEvents(t, s, models.EventLinkOpen)
	if len(rows) != 2 {
		t.Fatalf("link_open rows = %d, want one per buyer session", len(rows))
	}
	if rows[0].SessionHash == rows[1].SessionHash {
		t.Fatal("distinct buyer sessions must not share a session hash")
	}
}

func TestBeaconFallsBackToSuppliedSessionHashAndStoresItHashed(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "events-link" })

	guest := s.client.NewBrowser()
	guest.PostJSON("/c/events-link/events", beacon("link_open", nil)).
		AssertUnprocessable().AssertInvalid("session_hash")

	payload := beacon("link_open", map[string]any{"session_hash": "buyer-session-abc123"})
	guest.PostJSON("/c/events-link/events", payload).AssertNoContent()
	guest.PostJSON("/c/events-link/events", payload).AssertNoContent()

	rows := countEvents(t, s, models.EventLinkOpen)
	if len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1 deduplicated row", len(rows))
	}
	if rows[0].SessionHash == "buyer-session-abc123" || len(rows[0].SessionHash) != 64 {
		t.Fatalf("stored session hash = %q, want the supplied token hashed", rows[0].SessionHash)
	}
}

func TestBeaconProductViewRequiresAnOfferedProduct(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "full-link" })
	curated := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "curated-link"
		link.Scope = models.ScopeCurated
	})
	if err := model.Create(s.client.Context(), &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: curated.ID, ProductID: s.products[1].ID,
	}); err != nil {
		t.Fatal(err)
	}

	guest := s.client.NewBrowser()
	guest.Get("/c/full-link").AssertOK()
	guest.PostJSON("/c/full-link/events", beacon("product_view", map[string]any{"product_id": s.products[0].ID})).
		AssertNoContent()
	guest.PostJSON("/c/full-link/events", beacon("product_view", map[string]any{"product_id": s.products[0].ID})).
		AssertNoContent()
	if rows := countEvents(t, s, models.EventProductView); len(rows) != 1 || rows[0].ProductID == nil ||
		*rows[0].ProductID != s.products[0].ID {
		t.Fatalf("product_view rows = %+v, want one for the viewed product", rows)
	}

	guest.PostJSON("/c/full-link/events", beacon("product_view", nil)).
		AssertUnprocessable().AssertInvalid("product_id")
	foreign := s.client.Create(factories.Product)
	guest.PostJSON("/c/full-link/events", beacon("product_view", map[string]any{"product_id": foreign.ID})).
		AssertUnprocessable().AssertInvalid("product_id")

	guest.Get("/c/curated-link").AssertOK()
	guest.PostJSON("/c/curated-link/events", beacon("product_view", map[string]any{"product_id": s.products[0].ID})).
		AssertUnprocessable().AssertInvalid("product_id")
	guest.PostJSON("/c/curated-link/events", beacon("product_view", map[string]any{"product_id": s.products[1].ID})).
		AssertNoContent()
	if rows := countEvents(t, s, models.EventProductView); len(rows) != 2 {
		t.Fatalf("product_view rows = %d, want the full-link and curated-link views", len(rows))
	}
}

func TestBeaconSearchNormalizesAndDeduplicatesByTerm(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "search-link" })

	guest := s.client.NewBrowser()
	guest.Get("/c/search-link").AssertOK()
	guest.PostJSON("/c/search-link/events", beacon("search", map[string]any{"query": "  Taladro   Percutor "})).
		AssertNoContent()
	guest.PostJSON("/c/search-link/events", beacon("search", map[string]any{"query": "taladro percutor"})).
		AssertNoContent()
	guest.PostJSON("/c/search-link/events", beacon("search", map[string]any{"query": "sierra"})).
		AssertNoContent()
	guest.PostJSON("/c/search-link/events", beacon("search", map[string]any{"query": "   "})).
		AssertUnprocessable().AssertInvalid("query")

	rows := countEvents(t, s, models.EventSearch)
	if len(rows) != 2 {
		t.Fatalf("search rows = %d, want one per distinct term", len(rows))
	}
	if got := rows[0].Metadata.V["query"]; got != "taladro percutor" {
		t.Fatalf("stored query = %q, want normalized %q", got, "taladro percutor")
	}
}

func TestBeaconRejectsUnknownTypesClientQuoteSubmitAndUnavailableLinks(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()
	guest.Get("/c/quote-link").AssertOK()

	guest.PostJSON("/c/quote-link/events", beacon("click", nil)).
		AssertUnprocessable().AssertInvalid("event_type")
	guest.PostJSON("/c/quote-link/events", beacon("quote_submit", nil)).
		AssertUnprocessable().AssertInvalid("event_type")

	past := time.Now().Add(-time.Hour)
	s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "expired-events-link"
		link.ExpiresAt = &past
	})
	guest.PostJSON("/c/expired-events-link/events", beacon("link_open", nil)).AssertNotFound()
	guest.PostJSON("/c/no-such-link/events", beacon("link_open", nil)).AssertNotFound()

	s.client.AssertDatabaseCount("catalog_events", 0)
}

func TestBeaconRespectsPinLock(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "locked-events-link"
		link.PinHash = &pinHash
	})

	guest := s.client.NewBrowser()
	guest.Get("/c/locked-events-link").AssertOK().AssertProp("locked", true)
	guest.PostJSON("/c/locked-events-link/events", beacon("link_open", nil)).AssertNoContent()
	guest.PostJSON("/c/locked-events-link/events",
		beacon("product_view", map[string]any{"product_id": s.products[0].ID})).AssertForbidden()

	guest.PostJSON("/c/locked-events-link/unlock", map[string]any{"pin": "2468"}).
		AssertRedirect("/c/locked-events-link")
	guest.PostJSON("/c/locked-events-link/events",
		beacon("product_view", map[string]any{"product_id": s.products[0].ID})).AssertNoContent()

	if rows := countEvents(t, s, models.EventProductView); len(rows) != 1 {
		t.Fatalf("product_view rows = %d, want 1 after unlocking", len(rows))
	}
	if rows := countEvents(t, s, models.EventLinkOpen); len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1 for the locked visit", len(rows))
	}
}

// A buyer whose session unlocked the link before the beacon existed has
// no unlock cookie yet. Show issues one so their product views record.
func TestShowIssuesUnlockCookieForSessionUnlockedBuyers(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	link := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "preunlock-link"
		link.PinHash = &pinHash
	})

	guest := s.client.NewBrowser()
	guest.Get("/c/preunlock-link").AssertOK().AssertProp("locked", true)

	unlocked := guest.WithSession(map[string]any{fmt.Sprintf("catalog_unlock_%d", link.ID): pinHash})
	resp := unlocked.Get("/c/preunlock-link").AssertOK().AssertProp("locked", false)
	if resp.Cookie(fmt.Sprintf("bulto_unlock_%d", link.ID)) == nil {
		t.Fatal("Show must issue the unlock cookie for a session-unlocked buyer")
	}
	unlocked.PostJSON("/c/preunlock-link/events",
		beacon("product_view", map[string]any{"product_id": s.products[0].ID})).AssertNoContent()
}

// The beacon runs without a session, so a beacon landing after the quote
// POST but before the redirect GET must not consume the flashed receipt
// that opens WhatsApp (StartSession ages flash data on every request).
func TestBeaconBetweenQuotePostAndRedirectKeepsReceiptFlash(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()
	page := guest.Get("/c/quote-link").AssertOK()

	// Hold the redirect unfinished, fire a beacon, then complete the
	// Inertia visit the redirect points at.
	guest.WithoutRedirects().PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")
	guest.PostJSON("/c/quote-link/events", beacon("link_open", nil)).AssertNoContent()

	page.Reload().AssertFlash("quote.id", soleQuote(t, s).ID)
}

func TestQuoteSubmissionRecordsQuoteSubmitEventsPerProduct(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()
	guest.Get("/c/quote-link").AssertOK()

	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.caja, 3), line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")
	quote := soleQuote(t, s)

	rows := countEventsIn(t, s.client.Context(), s.workspace.ID, models.EventQuoteSubmit)
	if len(rows) != 2 {
		t.Fatalf("quote_submit rows = %d, want one per quoted product", len(rows))
	}
	wantProducts := map[int64]bool{s.products[0].ID: true, s.products[1].ID: true}
	for _, row := range rows {
		if row.ProductID == nil || !wantProducts[*row.ProductID] {
			t.Fatalf("quote_submit product = %v, want a quoted product", row.ProductID)
		}
		if got := row.Metadata.V["quote_id"]; got != fmt.Sprint(quote.ID) {
			t.Fatalf("quote_id metadata = %q, want %d", got, quote.ID)
		}
	}
	if rows[0].SessionHash == "" || rows[0].SessionHash != rows[1].SessionHash {
		t.Fatal("both products of one quote must share the buyer session hash")
	}

	// A second order from the same session is a second conversion, not a duplicate.
	guest.PostJSON("/c/quote-link/quotes", s.order(line(s.bulto, 1))).AssertRedirect("/c/quote-link")
	if rows := countEventsIn(t, s.client.Context(), s.workspace.ID, models.EventQuoteSubmit); len(rows) != 3 {
		t.Fatalf("quote_submit rows = %d, want 3 after the second quote", len(rows))
	}
}

func TestBeaconAddToCartRequiresAnOfferedProductAndDeduplicatesPerSession(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "cart-link" })
	curated := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "cart-curated-link"
		link.Scope = models.ScopeCurated
	})
	if err := model.Create(s.client.Context(), &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: curated.ID, ProductID: s.products[1].ID,
	}); err != nil {
		t.Fatal(err)
	}

	guest := s.client.NewBrowser()
	guest.Get("/c/cart-link").AssertOK()
	guest.PostJSON("/c/cart-link/events", beacon("add_to_cart", map[string]any{"product_id": s.products[0].ID})).
		AssertNoContent()
	// Re-adding the same product in the same session (stepper bumps,
	// reopening the sheet) is one cart-add signal, not many.
	guest.PostJSON("/c/cart-link/events", beacon("add_to_cart", map[string]any{"product_id": s.products[0].ID})).
		AssertNoContent()
	guest.PostJSON("/c/cart-link/events", beacon("add_to_cart", map[string]any{"product_id": s.products[1].ID})).
		AssertNoContent()
	if rows := countEvents(t, s, models.EventAddToCart); len(rows) != 2 {
		t.Fatalf("add_to_cart rows = %d, want one per product in the session", len(rows))
	}

	other := s.client.NewBrowser()
	other.Get("/c/cart-link").AssertOK()
	other.PostJSON("/c/cart-link/events", beacon("add_to_cart", map[string]any{"product_id": s.products[0].ID})).
		AssertNoContent()
	if rows := countEvents(t, s, models.EventAddToCart); len(rows) != 3 {
		t.Fatalf("add_to_cart rows = %d, want a second row for the other session", len(rows))
	}

	guest.PostJSON("/c/cart-link/events", beacon("add_to_cart", nil)).
		AssertUnprocessable().AssertInvalid("product_id")
	foreign := s.client.Create(factories.Product)
	guest.PostJSON("/c/cart-link/events", beacon("add_to_cart", map[string]any{"product_id": foreign.ID})).
		AssertUnprocessable().AssertInvalid("product_id")

	guest.Get("/c/cart-curated-link").AssertOK()
	guest.PostJSON("/c/cart-curated-link/events", beacon("add_to_cart", map[string]any{"product_id": s.products[0].ID})).
		AssertUnprocessable().AssertInvalid("product_id")
	if rows := countEvents(t, s, models.EventAddToCart); len(rows) != 3 {
		t.Fatalf("add_to_cart rows = %d, want no rows from rejected beacons", len(rows))
	}
}

// A buyer on a flaky connection may never get a beacon through. Quote
// submission is recorded server-side and must not depend on any beacon
// having been received for the session first.
func TestQuoteSubmissionSucceedsWithoutAnyPriorBeacons(t *testing.T) {
	s := newQuoteSetup(t)
	guest := s.client.NewBrowser()

	s.client.AssertDatabaseCount("catalog_events", 0)
	guest.WithoutRedirects().PostJSON("/c/quote-link/quotes", s.order(line(s.caja, 2), line(s.bulto, 1))).
		AssertRedirect("/c/quote-link")
	quote := soleQuote(t, s)

	guest.Get("/c/quote-link").AssertOK().
		AssertInertia("Catalog/Show").
		AssertFlash("quote.id", quote.ID)

	rows := countEventsIn(t, s.client.Context(), s.workspace.ID, models.EventQuoteSubmit)
	if len(rows) != 2 {
		t.Fatalf("quote_submit rows = %d, want one per quoted product", len(rows))
	}
	for _, eventType := range []models.EventType{
		models.EventLinkOpen, models.EventProductView, models.EventSearch, models.EventAddToCart,
	} {
		if rows := countEventsIn(t, s.client.Context(), s.workspace.ID, eventType); len(rows) != 0 {
			t.Fatalf("%s rows = %d, want none: no beacon was ever sent", eventType, len(rows))
		}
	}
}

// Locked precedes missing-product: a locked buyer's product event
// answers 403 even when it names no product at all.
func TestBeaconLockedBeatsMissingProduct(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "locked-missing-link"
		link.PinHash = &pinHash
	})

	guest := s.client.NewBrowser()
	guest.Get("/c/locked-missing-link").AssertOK().AssertProp("locked", true)
	guest.PostJSON("/c/locked-missing-link/events", beacon("product_view", nil)).AssertForbidden()
}

// Not-offered precedes the session failure: a sessionless product
// beacon for a product this link does not offer answers the
// product_id error, not session_hash.
func TestBeaconNotOfferedBeatsNoSession(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "full-link" })
	foreign := s.client.Create(factories.Product)

	guest := s.client.NewBrowser()
	guest.PostJSON("/c/full-link/events", beacon("product_view", map[string]any{"product_id": foreign.ID})).
		AssertUnprocessable().AssertInvalid("product_id")
}

// An unavailable token keeps its 404 ahead of every 422: both a rule
// failure (unknown event_type) and a bind type failure (product_id
// sent as a string) lose to the missing link.
func TestBeaconBadTokenBeatsBadBody(t *testing.T) {
	s := newLinksSetup(t)
	s.createLink(t, func(link *models.CatalogLink) { link.Token = "events-link" })

	guest := s.client.NewBrowser()
	guest.PostJSON("/c/no-such-link/events", beacon("click", nil)).AssertNotFound()
	guest.PostJSON("/c/no-such-link/events", beacon("product_view", map[string]any{"product_id": "abc"})).
		AssertNotFound()
}
