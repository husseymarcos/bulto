package feature_test

import (
	"fmt"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

type analyticsSetup struct {
	linksSetup
	url       string
	repLink   models.CatalogLink
	otherLink models.CatalogLink
	now       time.Time
}

// newAnalyticsSetup seeds buyer-intent activity on two reps' links:
// the rep's link has 2 opens, 9 views (Producto 1 x6 with no quotes,
// Producto 2 x3 with 1 quoted), 1 search and 2 quotes; the other rep's
// link has 5 opens, 9 views of Producto 3 and 1 quote. One extra open
// sits 40 days back, outside the default 30-day range.
func newAnalyticsSetup(t *testing.T) analyticsSetup {
	t.Helper()
	s := newLinksSetup(t)
	now := time.Now().UTC()

	repLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "rep-link"
		link.Title = "Enlace del vendedor"
		link.ClientLabel = new("Ferretería Sur")
	})
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "other-link"
		link.Title = "Enlace del otro vendedor"
		link.CreatedByMemberID = s.otherRep.ID
	})

	seed := func(link models.CatalogLink, product *models.Product, eventType models.EventType, session string, at time.Time, meta map[string]string) {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: link.ID,
			EventType: eventType, SessionHash: session, OccurredAt: at,
		}
		if product != nil {
			event.ProductID = &product.ID
		}
		if meta == nil {
			meta = map[string]string{}
		}
		event.Metadata.V = meta
		if err := model.Create(s.client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}

	seed(repLink, nil, models.EventLinkOpen, "s1", now.Add(-2*time.Hour), nil)
	seed(repLink, nil, models.EventLinkOpen, "s2", now.Add(-time.Hour), nil)
	for i := range 6 {
		seed(repLink, &s.products[0], models.EventProductView, fmt.Sprintf("v%d", i+1), now.Add(-time.Hour), nil)
	}
	for i := range 3 {
		seed(repLink, &s.products[1], models.EventProductView, fmt.Sprintf("w%d", i+1), now.Add(-3*time.Minute), nil)
	}
	seed(repLink, &s.products[1], models.EventQuoteSubmit, "s1", now.Add(-2*time.Minute), map[string]string{"quote_id": "101"})
	seed(repLink, nil, models.EventSearch, "s1", now.Add(-time.Hour), map[string]string{"query": "taladro"})
	seed(repLink, nil, models.EventLinkOpen, "old1", now.Add(-40*24*time.Hour), nil)

	for i := range 5 {
		seed(otherLink, nil, models.EventLinkOpen, fmt.Sprintf("o%d", i+1), now.Add(-10*time.Minute), nil)
	}
	for i := range 9 {
		seed(otherLink, &s.products[2], models.EventProductView, fmt.Sprintf("o%d", i%5+1), now.Add(-time.Hour), nil)
	}

	// One rep quote snapshots products[1] (matching its quote_submit
	// event); the other snapshots products[0] with no event at all, as
	// every quote placed before event tracking shipped looks.
	s.client.Create(factories.QuoteRequest.For("catalog_link", repLink), func(q *models.QuoteRequest) {
		q.Items.V = []models.QuoteItem{{ProductID: s.products[1].ID, SKU: s.products[1].SKU, Name: s.products[1].Name}}
	})
	s.client.Create(factories.QuoteRequest.For("catalog_link", repLink), func(q *models.QuoteRequest) {
		q.Items.V = []models.QuoteItem{{ProductID: s.products[0].ID, SKU: s.products[0].SKU, Name: s.products[0].Name}}
	})
	s.client.Create(factories.QuoteRequest.For("catalog_link", otherLink))

	return analyticsSetup{
		linksSetup: s, url: s.base + "/analytics",
		repLink: repLink, otherLink: otherLink, now: now,
	}
}

func userName(t *testing.T, s analyticsSetup, userID int64) string {
	t.Helper()
	user, err := model.Find[models.User](s.client.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return user.Name
}

func TestAdminAnalyticsAggregatesProductsLinksAndReps(t *testing.T) {
	s := newAnalyticsSetup(t)
	admin := s.client.ActingAs(s.admin.User)

	admin.Get(s.url).AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("member_role", "admin").
		AssertProp("totals.opens", 7).
		AssertProp("totals.product_views", 18).
		AssertProp("totals.searches", 1).
		AssertProp("totals.quotes", 3).
		AssertProp("totals.sessions", 16).
		AssertProp("top_products.0.sku", s.products[2].SKU).
		AssertProp("top_products.0.views", 9).
		AssertProp("top_products.1.sku", s.products[0].SKU).
		AssertProp("top_products.1.views", 6).
		// Producto 1 has a saved quote but no quote_submit event; the
		// snapshot count keeps it out of the zero-quote signal.
		AssertProp("top_products.1.quotes", 1).
		AssertProp("top_products.2.sku", s.products[1].SKU).
		AssertProp("top_products.2.quotes", 1).
		AssertProp("zero_quote_products.0.sku", s.products[2].SKU).
		AssertPropMissing("zero_quote_products.1").
		AssertProp("by_link.0.link_id", s.otherLink.ID).
		AssertProp("by_link.0.opens", 5).
		AssertProp("by_link.0.quotes", 1).
		AssertProp("by_link.0.rep_name", userName(t, s, s.otherRep.UserID)).
		AssertProp("by_link.1.link_id", s.repLink.ID).
		AssertProp("by_link.1.opens", 2).
		AssertProp("by_link.1.quotes", 2).
		AssertProp("by_link.1.client_label", "Ferretería Sur").
		AssertProp("by_rep.0.member_id", s.otherRep.ID).
		AssertProp("by_rep.0.opens", 5).
		AssertProp("by_rep.0.quotes", 1).
		AssertProp("by_rep.1.member_id", s.rep.ID).
		AssertProp("by_rep.1.opens", 2).
		AssertProp("by_rep.1.quotes", 2).
		AssertProp("recent.0.link_id", s.repLink.ID).
		AssertProp("recent.0.event_type", "product_view")

	admin.Get(fmt.Sprintf("%s?link_id=%d", s.url, s.otherLink.ID)).AssertOK().
		AssertProp("recent.0.link_id", s.otherLink.ID).
		AssertProp("recent.0.event_type", "link_open").
		AssertProp("totals.opens", 5)
}

func TestRepAnalyticsOnlyCoversOwnLinks(t *testing.T) {
	s := newAnalyticsSetup(t)
	rep := s.repClient()

	rep.Get(s.url).AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("member_role", "rep").
		AssertProp("totals.opens", 2).
		AssertProp("totals.product_views", 9).
		AssertProp("totals.searches", 1).
		AssertProp("totals.quotes", 2).
		AssertProp("totals.sessions", 11).
		AssertPropMissing("top_products").
		AssertPropMissing("zero_quote_products").
		AssertPropMissing("by_rep").
		AssertProp("by_link.0.link_id", s.repLink.ID).
		AssertPropMissing("by_link.1").
		AssertProp("links.0.id", s.repLink.ID).
		AssertPropMissing("links.1").
		AssertProp("recent.0.link_id", s.repLink.ID).
		AssertProp("recent.0.event_type", "product_view").
		AssertProp("recent.0.product_sku", s.products[1].SKU)
}

func TestRepCannotProbeAnotherRepsLinkThroughTheFilter(t *testing.T) {
	s := newAnalyticsSetup(t)
	rep := s.repClient()

	rep.Get(fmt.Sprintf("%s?link_id=%d", s.url, s.otherLink.ID)).AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("totals.opens", 0).
		AssertProp("totals.quotes", 0).
		AssertPropMissing("by_link.0").
		AssertPropMissing("recent.0")

	rep.Get(fmt.Sprintf("%s?link_id=%d", s.url, s.repLink.ID)).AssertOK().
		AssertProp("totals.opens", 2).
		AssertProp("by_link.0.link_id", s.repLink.ID)
}

func TestAnalyticsHonorsDateRanges(t *testing.T) {
	s := newAnalyticsSetup(t)
	admin := s.client.ActingAs(s.admin.User)
	// The handler reads dates in Buenos Aires time (UTC-3), so "today" must too.
	now := time.Now().In(time.FixedZone("ART", -3*60*60))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	wide := fmt.Sprintf("?from=%s&to=%s",
		today.AddDate(0, 0, -40).Format("2006-01-02"), today.Format("2006-01-02"))
	admin.Get(s.url+wide).AssertOK().
		AssertProp("totals.opens", 8).
		AssertProp("range.from", today.AddDate(0, 0, -40).Format("2006-01-02"))

	future := today.AddDate(0, 0, 1).Format("2006-01-02")
	admin.Get(fmt.Sprintf("%s?from=%s&to=%s", s.url, future, future)).AssertOK().
		AssertProp("totals.opens", 0).
		AssertPropMissing("by_link.0").
		AssertPropMissing("recent.0")

	admin.Get(s.url+"?from=2026-13-40").AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("errors.from", "Usá el formato AAAA-MM-DD.")
	admin.Get(s.url+"?from=2999-01-02&to=2026-01-01").AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("errors.from", "La fecha inicial debe ser igual o anterior a la final.")
}

// Range dates are Argentina calendar dates: an open at 23:30 local time
// yesterday (02:30 UTC today) belongs to yesterday, even though a UTC
// day boundary would place it today.
func TestAnalyticsRangesUseArgentinaDates(t *testing.T) {
	s := newAnalyticsSetup(t)
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		loc = time.FixedZone("America/Argentina/Buenos_Aires", -3*60*60)
	}
	arNow := s.now.In(loc)
	yesterday := arNow.AddDate(0, 0, -1)
	lateYesterday := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 30, 0, 0, loc)
	earlyToday := time.Date(arNow.Year(), arNow.Month(), arNow.Day(), 0, 30, 0, 0, loc)

	for _, seed := range []struct {
		at      time.Time
		session string
	}{{lateYesterday, "tz-late"}, {earlyToday, "tz-early"}} {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: s.repLink.ID,
			EventType: models.EventLinkOpen, SessionHash: seed.session, OccurredAt: seed.at,
		}
		event.Metadata.V = map[string]string{}
		if err := model.Create(s.client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}

	repOpensOn := func(day time.Time) int {
		want := day.Format("2006-01-02")
		n := 0
		for _, at := range []time.Time{s.now.Add(-2 * time.Hour), s.now.Add(-time.Hour)} {
			if at.In(loc).Format("2006-01-02") == want {
				n++
			}
		}
		return n
	}

	admin := s.client.ActingAs(s.admin.User)
	today := fmt.Sprintf("?from=%s&to=%s&link_id=%d", arNow.Format("2006-01-02"), arNow.Format("2006-01-02"), s.repLink.ID)
	admin.Get(s.url+today).AssertOK().
		AssertProp("totals.opens", repOpensOn(arNow)+1)
	yesterdayRange := fmt.Sprintf("?from=%s&to=%s&link_id=%d", yesterday.Format("2006-01-02"), yesterday.Format("2006-01-02"), s.repLink.ID)
	admin.Get(s.url+yesterdayRange).AssertOK().
		AssertProp("totals.opens", repOpensOn(yesterday)+1)
}

func TestAnalyticsRejectsNonMembers(t *testing.T) {
	s := newAnalyticsSetup(t)
	outsider := s.client.Create(factories.WorkspaceMember)

	s.client.ActingAs(outsider.User).Get(s.url).AssertNotFound()
	s.client.NewBrowser().Get(s.url).AssertRedirect("/login")
}

// The charts read a zero-filled daily series over the chosen range plus
// the cart-add total, both scoped exactly like the other aggregates:
// admins see every link, reps only their own.
func TestAnalyticsSeriesPropAndAddToCartTotal(t *testing.T) {
	s := newAnalyticsSetup(t)
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		loc = time.FixedZone("America/Argentina/Buenos_Aires", -3*60*60)
	}
	arNow := s.now.In(loc)
	today := time.Date(arNow.Year(), arNow.Month(), arNow.Day(), 12, 0, 0, 0, loc)
	twoDaysAgo := today.AddDate(0, 0, -2)

	seed := func(link models.CatalogLink, product *models.Product, eventType models.EventType, session string, at time.Time) {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: link.ID,
			EventType: eventType, SessionHash: session, OccurredAt: at,
		}
		if product != nil {
			event.ProductID = &product.ID
		}
		event.Metadata.V = map[string]string{}
		if err := model.Create(s.client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}
	seed(s.repLink, &s.products[0], models.EventAddToCart, "cart-rep", today)
	seed(s.otherLink, &s.products[2], models.EventAddToCart, "cart-other", today)
	seed(s.repLink, nil, models.EventLinkOpen, "two-days-ago", twoDaysAgo)

	admin := s.client.ActingAs(s.admin.User)
	admin.Get(s.url).AssertOK().
		AssertProp("totals.add_to_cart", 2).
		AssertProp("series.29.date", today.Format("2006-01-02")).
		AssertProp("series.29.add_to_cart", 2).
		AssertProp("series.27.date", twoDaysAgo.Format("2006-01-02")).
		AssertProp("series.27.opens", 1).
		AssertPropMissing("series.30")

	week := fmt.Sprintf("?from=%s&to=%s",
		today.AddDate(0, 0, -6).Format("2006-01-02"), today.Format("2006-01-02"))
	admin.Get(s.url+week).AssertOK().
		AssertProp("series.6.date", today.Format("2006-01-02")).
		AssertProp("series.6.add_to_cart", 2).
		AssertPropMissing("series.7")

	rep := s.repClient()
	rep.Get(s.url).AssertOK().
		AssertProp("totals.add_to_cart", 1).
		AssertProp("series.29.add_to_cart", 1).
		AssertProp("series.27.opens", 1)
}
