package feature_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/intent"
	"app/models"
)

func TestRecorderDeduplicatesPerType(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-other-link" })

	buyer := intent.Buyer{SessionHash: "session-a"}
	record := func(b intent.Buyer, on models.CatalogLink, e intent.Event) {
		t.Helper()
		if err := intent.Record(ctx, on, b, e); err != nil {
			t.Fatal(err)
		}
	}
	open := intent.Event{Type: models.EventLinkOpen}
	record(buyer, link, open)
	record(buyer, link, open)
	if rows := countEventsIn(t, ctx, s.workspace.ID, models.EventLinkOpen); len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1 deduplicated row", len(rows))
	}

	// The same session on a different link is a different signal.
	record(buyer, otherLink, open)
	record(intent.Buyer{SessionHash: "session-b"}, link, open)
	if rows := countEventsIn(t, ctx, s.workspace.ID, models.EventLinkOpen); len(rows) != 3 {
		t.Fatalf("link_open rows = %d, want one per link and session", len(rows))
	}

	view := func(product models.Product) intent.Event {
		return intent.Event{Type: models.EventProductView, ProductID: &product.ID}
	}
	record(buyer, link, view(s.products[0]))
	record(buyer, link, view(s.products[0]))
	record(buyer, link, view(s.products[1]))
	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventProductView)
	if len(rows) != 2 {
		t.Fatalf("product_view rows = %d, want one per viewed product", len(rows))
	}
	if rows[0].ProductID == nil || *rows[0].ProductID != s.products[0].ID ||
		rows[1].ProductID == nil || *rows[1].ProductID != s.products[1].ID {
		t.Fatalf("product_view products = %v, %v", rows[0].ProductID, rows[1].ProductID)
	}
}

func TestRecorderNormalizesSearchesAndRejectsBlank(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-search-link" })
	buyer := intent.Buyer{SessionHash: "session-a"}
	search := func(query string) error {
		return intent.Record(ctx, link, buyer, intent.Event{Type: models.EventSearch, Query: query})
	}

	if err := search("  Taladro   Percutor "); err != nil {
		t.Fatal(err)
	}
	if err := search("TALADRO percutor"); err != nil {
		t.Fatal(err)
	}
	if err := search("sierra"); err != nil {
		t.Fatal(err)
	}
	if err := search("   "); !errors.Is(err, intent.ErrEmptyQuery) {
		t.Fatalf("blank search err = %v, want intent.ErrEmptyQuery", err)
	}

	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventSearch)
	if len(rows) != 2 {
		t.Fatalf("search rows = %d, want one per distinct term", len(rows))
	}
	if got := rows[0].Metadata.V["query"]; got != "taladro percutor" {
		t.Fatalf("stored query = %q, want normalized %q", got, "taladro percutor")
	}
}

func TestRecorderSearchDedupMatchesStoredQuery(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-search-sql-link" })
	buyer := intent.Buyer{SessionHash: "session-a"}
	search := func(query string) {
		t.Helper()
		if err := intent.Record(ctx, link, buyer, intent.Event{Type: models.EventSearch, Query: query}); err != nil {
			t.Fatal(err)
		}
	}
	seedSearch := func(metadata map[string]string) {
		t.Helper()
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: link.ID,
			EventType: models.EventSearch, SessionHash: "session-a", OccurredAt: time.Now(),
		}
		event.Metadata.V = metadata
		if err := model.Create(ctx, &event); err != nil {
			t.Fatal(err)
		}
	}
	seedSearch(map[string]string{})
	seedSearch(map[string]string{"query": "Taladro"})

	search("taladro")
	search("TALADRO")
	search("  sierra   electrica ")
	search("sierra electrica")

	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventSearch)
	if len(rows) != 4 {
		t.Fatalf("search rows = %d, want 4 (2 seeds plus taladro and sierra electrica)", len(rows))
	}
	if got := rows[2].Metadata.V["query"]; got != "taladro" {
		t.Fatalf("third stored query = %q, want normalized %q", got, "taladro")
	}
	if got := rows[3].Metadata.V["query"]; got != "sierra electrica" {
		t.Fatalf("fourth stored query = %q, want normalized %q", got, "sierra electrica")
	}
}

func TestRecorderProductViewDedupAmongManySessions(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-views-link" })
	for i := range 50 {
		seedIntentEvent(t, s, link, &s.products[0], models.EventProductView,
			fmt.Sprintf("other-session-%d", i), time.Now())
	}

	buyer := intent.Buyer{SessionHash: "session-a"}
	view := func(product models.Product) {
		t.Helper()
		if err := intent.Record(ctx, link, buyer, intent.Event{
			Type: models.EventProductView, ProductID: &product.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	view(s.products[0])
	view(s.products[0])
	view(s.products[1])

	rows, err := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", s.workspace.ID).
		WhereEq("event_type", models.EventProductView).
		WhereEq("session_hash", "session-a").
		OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("session-a view rows = %d, want one per viewed product", len(rows))
	}
}

func TestRecorderSessionFallbackStoresSuppliedTokenHashed(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-fallback-link" })

	if err := intent.Record(ctx, link, intent.Buyer{}, intent.Event{Type: models.EventLinkOpen}); !errors.Is(err, intent.ErrNoSession) {
		t.Fatalf("sessionless record err = %v, want intent.ErrNoSession", err)
	}
	for _, bad := range []string{"abc", "bad token!"} {
		token := bad
		err := intent.Record(ctx, link, intent.Buyer{}, intent.Event{
			Type: models.EventLinkOpen, SessionToken: &token,
		})
		if !errors.Is(err, intent.ErrNoSession) {
			t.Fatalf("token %q err = %v, want intent.ErrNoSession", bad, err)
		}
	}

	token := "buyer-session-abc123"
	event := intent.Event{Type: models.EventLinkOpen, SessionToken: &token}
	for range 2 {
		if err := intent.Record(ctx, link, intent.Buyer{}, event); err != nil {
			t.Fatal(err)
		}
	}
	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventLinkOpen)
	if len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1 deduplicated row", len(rows))
	}
	sum := sha256.Sum256([]byte(token))
	if want := hex.EncodeToString(sum[:]); rows[0].SessionHash != want {
		t.Fatalf("stored session hash = %q, want sha256 of supplied token %q", rows[0].SessionHash, want)
	}
}

func fallbackHash(quoteID, productID int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("quote:%d:%d", quoteID, productID)))
	return hex.EncodeToString(sum[:])
}

func TestRecordQuoteHashesFallbackPerProduct(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-quote-link" })
	items := []models.QuoteItem{
		{ProductID: s.products[0].ID}, {ProductID: s.products[1].ID}, {ProductID: s.products[0].ID},
	}

	if err := intent.RecordQuote(ctx, link, intent.Buyer{}, 42, items); err != nil {
		t.Fatal(err)
	}
	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventQuoteSubmit)
	if len(rows) != 2 {
		t.Fatalf("quote_submit rows = %d, want one per distinct product", len(rows))
	}
	for _, row := range rows {
		if row.ProductID == nil {
			t.Fatal("quote_submit row without product")
		}
		if want := fallbackHash(42, *row.ProductID); row.SessionHash != want {
			t.Fatalf("fallback hash = %q, want %q", row.SessionHash, want)
		}
		if got := row.Metadata.V["quote_id"]; got != "42" {
			t.Fatalf("quote_id metadata = %q, want 42", got)
		}
	}

	// A second order without a buyer cookie hashes differently, and a
	// buyer with a session shares one hash across its products.
	if err := intent.RecordQuote(ctx, link, intent.Buyer{}, 43, items[:1]); err != nil {
		t.Fatal(err)
	}
	if err := intent.RecordQuote(ctx, link, intent.Buyer{SessionHash: "sess"}, 44, items[:2]); err != nil {
		t.Fatal(err)
	}
	rows = countEventsIn(t, ctx, s.workspace.ID, models.EventQuoteSubmit)
	if len(rows) != 5 {
		t.Fatalf("quote_submit rows = %d, want 5 after two more orders", len(rows))
	}
	if rows[2].SessionHash != fallbackHash(43, s.products[0].ID) {
		t.Fatalf("second order hash = %q, want its own fallback hash", rows[2].SessionHash)
	}
	if rows[3].SessionHash != "sess" || rows[4].SessionHash != "sess" {
		t.Fatalf("session hashes = %q, %q, want the shared buyer hash", rows[3].SessionHash, rows[4].SessionHash)
	}
}

func TestRecordQuoteBatchesDistinctProductsInFirstSeenOrder(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "recorder-batch-link" })

	// An empty cart records nothing and succeeds.
	if err := intent.RecordQuote(ctx, link, intent.Buyer{SessionHash: "sess"}, 7, nil); err != nil {
		t.Fatal(err)
	}
	if rows := countEventsIn(t, ctx, s.workspace.ID, models.EventQuoteSubmit); len(rows) != 0 {
		t.Fatalf("quote_submit rows = %d, want 0 for an empty cart", len(rows))
	}

	items := []models.QuoteItem{
		{ProductID: s.products[1].ID}, {ProductID: s.products[0].ID}, {ProductID: s.products[1].ID},
	}
	if err := intent.RecordQuote(ctx, link, intent.Buyer{SessionHash: "sess"}, 7, items); err != nil {
		t.Fatal(err)
	}
	rows := countEventsIn(t, ctx, s.workspace.ID, models.EventQuoteSubmit)
	if len(rows) != 2 {
		t.Fatalf("quote_submit rows = %d, want one per distinct product", len(rows))
	}
	for i, productID := range []int64{s.products[1].ID, s.products[0].ID} {
		row := rows[i]
		if row.ProductID == nil || *row.ProductID != productID ||
			row.WorkspaceID != s.workspace.ID || row.CatalogLinkID != link.ID ||
			row.EventType != models.EventQuoteSubmit || row.SessionHash != "sess" ||
			row.Metadata.V["quote_id"] != "7" || row.OccurredAt.IsZero() {
			t.Fatalf("row %d = %+v, want product %d of link %d", i, row, productID, link.ID)
		}
	}
}

func seedIntentEvent(t *testing.T, s linksSetup, link models.CatalogLink, product *models.Product, eventType models.EventType, session string, at time.Time) {
	t.Helper()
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

func visibleQuotes(member models.WorkspaceMember) func() *model.Builder[models.QuoteRequest] {
	return func() *model.Builder[models.QuoteRequest] {
		return models.QuoteRequestsVisibleTo(member)(model.Query[models.QuoteRequest]())
	}
}

func TestMetricsCountsSessionsAndBreakdowns(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "metrics-rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "metrics-other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})
	rng := intent.Range{
		Start: intent.DayStart(time.Now()).AddDate(0, 0, -7),
		End:   intent.DayStart(time.Now()).AddDate(0, 0, 1),
	}
	at := rng.Start.Add(2 * time.Hour)

	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s2", at)
	for _, session := range []string{"v1", "v2", "v3"} {
		seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, session, at)
	}
	seedIntentEvent(t, s, repLink, &s.products[1], models.EventProductView, "s1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventSearch, "s1", at)
	seedIntentEvent(t, s, repLink, &s.products[1], models.EventQuoteSubmit, "s1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "old", rng.Start.Add(-time.Hour))
	seedIntentEvent(t, s, otherLink, nil, models.EventLinkOpen, "o1", at)

	quote := func(link models.CatalogLink, at time.Time, products ...models.Product) {
		items := make([]models.QuoteItem, 0, len(products))
		for _, product := range products {
			items = append(items, models.QuoteItem{ProductID: product.ID})
		}
		s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.CreatedAt = at
			q.Items.V = items
		})
	}
	quote(repLink, at, s.products[0], s.products[0], s.products[1])
	quote(repLink, at, s.products[0], s.products[2])
	quote(repLink, rng.Start.Add(-time.Hour), s.products[1])

	metrics := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	counts, err := metrics.Counts(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if want := (intent.Counts{Opens: 2, ProductViews: 4, Searches: 1, Sessions: 5}); counts != want {
		t.Fatalf("counts = %+v, want %+v", counts, want)
	}
	opensByLink, err := metrics.OpensByLink(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if len(opensByLink) != 1 || opensByLink[repLink.ID] != 2 {
		t.Fatalf("opens by link = %v, want only the rep link with 2", opensByLink)
	}
	viewsByProduct, err := metrics.ProductViews(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if len(viewsByProduct) != 2 || viewsByProduct[s.products[0].ID] != 3 || viewsByProduct[s.products[1].ID] != 1 {
		t.Fatalf("views by product = %v, want 3 and 1", viewsByProduct)
	}

	stats, err := metrics.Quotes(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 2 || stats.ByLink[repLink.ID] != 2 || stats.ByRep[s.rep.ID] != 2 {
		t.Fatalf("quote stats = %+v, want total 2 on the rep link for the rep", stats)
	}
	if stats.ByProduct[s.products[0].ID] != 2 || stats.ByProduct[s.products[1].ID] != 1 ||
		stats.ByProduct[s.products[2].ID] != 1 {
		t.Fatalf("quotes by product = %v, want products counted once per quote", stats.ByProduct)
	}

	activity, err := metrics.ProductActivity(ctx, rng, stats.ByProduct)
	if err != nil {
		t.Fatal(err)
	}
	if len(activity) != 3 {
		t.Fatalf("product activity rows = %d, want 3", len(activity))
	}
	if activity[0].ProductID != s.products[0].ID || activity[0].Views != 3 || activity[0].Quotes != 2 {
		t.Fatalf("first activity row = %+v, want most-viewed product", activity[0])
	}
	if activity[2].ProductID != s.products[2].ID || activity[2].Views != 0 || activity[2].Quotes != 1 {
		t.Fatalf("last activity row = %+v, want the quoted-but-unviewed product", activity[2])
	}
}

func TestMetricsWeeklyEventsBucketsByArgentinaDay(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "metrics-weekly-link" })

	tomorrow := intent.DayStart(time.Now()).AddDate(0, 0, 1)
	from := tomorrow.AddDate(0, 0, -49)
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "w0", from.AddDate(0, 0, 1).Add(10*time.Hour))
	seedIntentEvent(t, s, link, &s.products[0], models.EventProductView, "w6a", from.AddDate(0, 0, 43).Add(10*time.Hour))
	seedIntentEvent(t, s, link, &s.products[0], models.EventProductView, "w6b", from.AddDate(0, 0, 44).Add(10*time.Hour))
	weekOneStart := from.AddDate(0, 0, 7)
	// 23:30 Argentina on the last day of week 0 is 02:30 UTC on the next
	// day; the UTC day boundary must not push it into week 1.
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "edge0", weekOneStart.Add(-30*time.Minute))
	seedIntentEvent(t, s, link, &s.products[1], models.EventProductView, "edge1", weekOneStart.Add(30*time.Minute))
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "before", from.Add(-time.Hour))

	metrics := intent.NewMetrics(s.workspace.ID, []int64{link.ID}, visibleQuotes(s.admin))
	weeks, err := metrics.WeeklyEvents(ctx, from, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(weeks) != 7 {
		t.Fatalf("weeks = %d, want 7", len(weeks))
	}
	for i, week := range weeks {
		if want := from.AddDate(0, 0, 7*i).Format(time.DateOnly); week.Start.Format(time.DateOnly) != want {
			t.Fatalf("week %d start = %s, want %s", i, week.Start.Format(time.DateOnly), want)
		}
	}
	if weeks[0].Opens != 2 || weeks[0].Views != 0 {
		t.Fatalf("week 0 = %+v, want 2 opens (including the late-night edge) and no views", weeks[0])
	}
	if weeks[1].Opens != 0 || weeks[1].Views != 1 {
		t.Fatalf("week 1 = %+v, want the 00:30 view only", weeks[1])
	}
	if weeks[6].Opens != 0 || weeks[6].Views != 2 {
		t.Fatalf("week 6 = %+v, want 2 views", weeks[6])
	}
}

func TestParseRangeDefaultsAndErrors(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if rng.To != "2026-06-15" || rng.From != "2026-05-17" {
		t.Fatalf("default range = %s..%s, want 2026-05-17..2026-06-15", rng.From, rng.To)
	}
	if want := intent.DayStart(now).AddDate(0, 0, 1); !rng.End.Equal(want) {
		t.Fatalf("range end = %v, want %v", rng.End, want)
	}

	rng, err = intent.ParseRange("2026-06-01", "2026-06-10", now)
	if err != nil {
		t.Fatal(err)
	}
	if rng.From != "2026-06-01" || rng.To != "2026-06-10" || !rng.Start.Equal(intent.DayStart(rng.Start)) {
		t.Fatalf("explicit range = %+v", rng)
	}

	for _, tc := range [][2]string{
		{"2026-13-40", ""},
		{"", "not-a-date"},
		{"2026-06-11", "2026-06-10"},
		{"2025-01-01", "2026-06-15"},
	} {
		if _, err := intent.ParseRange(tc[0], tc[1], now); err == nil {
			t.Fatalf("ParseRange(%q, %q) err = nil, want an error", tc[0], tc[1])
		}
	}
}
