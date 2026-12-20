package feature_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/migrations"
	"app/intent"
	"app/models"
)

func assertJSONEqual(t *testing.T, label string, got, want any) {
	t.Helper()
	gotRaw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s marshal got: %v", label, err)
	}
	wantRaw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("%s marshal want: %v", label, err)
	}
	if string(gotRaw) != string(wantRaw) {
		t.Fatalf("%s mismatch:\n got: %s\nwant: %s", label, gotRaw, wantRaw)
	}
}

func TestAnalyticsAndDashboardRollupParityWithRawScan(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()

	repLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "parity-rep-link"
		link.Title = "Parity Rep Link"
		link.ClientLabel = new("Cliente Sur")
	})
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "parity-other-link"
		link.Title = "Parity Other Link"
		link.CreatedByMemberID = s.otherRep.ID
	})

	links, err := model.Query[models.CatalogLink]().
		WhereEq("workspace_id", s.workspace.ID).
		With("created_by_member.user").
		OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var repLinks []models.CatalogLink
	for _, l := range links {
		if l.CreatedByMemberID == s.rep.ID {
			repLinks = append(repLinks, l)
		}
	}

	loc := intent.Location()
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, loc)
	today := intent.DayStart(now)
	yesterday := today.AddDate(0, 0, -1)
	tenDaysAgo := today.AddDate(0, 0, -10)
	fortyDaysAgo := today.AddDate(0, 0, -40)

	// Include exact UTC/ART midnight boundary timestamps (02:59:59Z = 23:59:59 ART, 03:00:00Z = 00:00:00 ART).
	beforeMidnight := today.Add(-time.Second).UTC()
	atMidnight := today.UTC()

	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s1", beforeMidnight)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s2", atMidnight)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "s1", beforeMidnight)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "s2", atMidnight)
	seedIntentEvent(t, s, repLink, &s.products[1], models.EventAddToCart, "s1", atMidnight)
	seedIntentEvent(t, s, repLink, nil, models.EventSearch, "s1", atMidnight)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventQuoteSubmit, "q-sess-1", atMidnight)
	seedIntentEvent(t, s, otherLink, nil, models.EventLinkOpen, "s1", tenDaysAgo.Add(2*time.Hour))
	seedIntentEvent(t, s, otherLink, &s.products[2], models.EventProductView, "o1", tenDaysAgo.Add(3*time.Hour))
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "old-sess", fortyDaysAgo.Add(time.Hour))

	quote := func(link models.CatalogLink, repID int64, cents int64, currency models.Currency, status models.QuoteStatus, at time.Time, items []models.QuoteItem) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = repID
			q.TotalCents = cents
			q.Currency = currency
			q.Status = status
			q.CreatedAt = at
			q.UpdatedAt = at
			q.Items.V = items
		})
	}
	quote(repLink, s.rep.ID, 15_000, models.ARS, models.QuoteNew, beforeMidnight, []models.QuoteItem{
		{ProductID: s.products[0].ID}, {ProductID: s.products[0].ID}, {ProductID: s.products[1].ID},
	})
	quote(repLink, s.rep.ID, 0, models.ARS, models.QuoteNew, atMidnight, nil)
	quote(repLink, s.otherRep.ID, 25_000, models.USD, models.QuoteContacted, atMidnight, []models.QuoteItem{
		{ProductID: s.products[1].ID},
	})
	quote(otherLink, s.otherRep.ID, 40_000, models.ARS, models.QuoteClosed, tenDaysAgo.Add(4*time.Hour), []models.QuoteItem{
		{ProductID: s.products[2].ID},
	})
	quote(repLink, s.rep.ID, 9_000, models.ARS, models.QuoteClosed, fortyDaysAgo.Add(2*time.Hour), []models.QuoteItem{
		{ProductID: s.products[0].ID},
	})

	rng30d, err := intent.ParseRange(today.AddDate(0, 0, -29).Format(time.DateOnly), today.Format(time.DateOnly), now)
	if err != nil {
		t.Fatal(err)
	}
	rng2d, err := intent.ParseRange(yesterday.Format(time.DateOnly), today.Format(time.DateOnly), now)
	if err != nil {
		t.Fatal(err)
	}

	allIDs := []int64{repLink.ID, otherLink.ID}
	adminMetrics := intent.NewMetrics(s.workspace.ID, allIDs, visibleQuotes(s.admin))
	repMetrics := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	singleMetrics := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.admin))

	checkAnalytics := func(name string, m intent.Metrics, rng intent.Range, scopedLinks []models.CatalogLink, isAdmin bool) {
		t.Helper()
		got, err := m.Analytics(ctx, rng, scopedLinks, isAdmin)
		if err != nil {
			t.Fatalf("%s rollup: %v", name, err)
		}
		want, err := m.WithRawScan().Analytics(ctx, rng, scopedLinks, isAdmin)
		if err != nil {
			t.Fatalf("%s raw: %v", name, err)
		}
		assertJSONEqual(t, name, got, want)
	}
	checkDashboard := func(name string, m intent.Metrics, scopedLinks []models.CatalogLink) {
		t.Helper()
		got, err := m.Dashboard(ctx, now, models.ARS, scopedLinks)
		if err != nil {
			t.Fatalf("%s rollup: %v", name, err)
		}
		want, err := m.WithRawScan().Dashboard(ctx, now, models.ARS, scopedLinks)
		if err != nil {
			t.Fatalf("%s raw: %v", name, err)
		}
		assertJSONEqual(t, name, got, want)
	}

	checkAnalytics("admin-30d", adminMetrics, rng30d, links, true)
	checkAnalytics("admin-2d", adminMetrics, rng2d, links, true)
	checkAnalytics("rep-30d", repMetrics, rng30d, repLinks, false)
	checkAnalytics("single-link-30d", singleMetrics, rng30d, repLinks, true)
	checkDashboard("dashboard-admin", adminMetrics, links)
	checkDashboard("dashboard-rep", repMetrics, repLinks)

	// Confirm the rollup path is actually used (not silently falling back to raw tables):
	// clearing the rollup tables must drop rollup-backed totals to 0 while raw scan stays non-zero.
	for _, tbl := range []string{"daily_event_counts", "daily_product_views", "daily_sessions", "daily_quote_rollups", "daily_product_quotes"} {
		if _, err := db.Exec(ctx, "DELETE FROM "+tbl); err != nil {
			t.Fatal(err)
		}
	}
	clearedAdmin, err := adminMetrics.Analytics(ctx, rng30d, links, true)
	if err != nil {
		t.Fatal(err)
	}
	if clearedAdmin.Totals != (intent.Totals{}) {
		t.Fatalf("admin totals after clearing rollups = %+v, want all zeros (proving rollups are queried)", clearedAdmin.Totals)
	}
	clearedRep, err := repMetrics.Analytics(ctx, rng30d, repLinks, false)
	if err != nil {
		t.Fatal(err)
	}
	if clearedRep.Totals != (intent.Totals{}) {
		t.Fatalf("rep totals after clearing rollups = %+v, want all zeros (proving rep scope uses rollups)", clearedRep.Totals)
	}
	clearedDash, err := adminMetrics.Dashboard(ctx, now, models.ARS, links)
	if err != nil {
		t.Fatal(err)
	}
	if clearedDash.KPIs.Quotes.Current != 0 || clearedDash.Revenue.TotalCents != 0 {
		t.Fatalf("dashboard after clearing rollups = %+v, want zeroed KPIs and revenue", clearedDash)
	}
	rawStillNonZero, err := adminMetrics.WithRawScan().Analytics(ctx, rng30d, links, true)
	if err != nil {
		t.Fatal(err)
	}
	if rawStillNonZero.Totals.Opens == 0 || rawStillNonZero.Totals.Quotes == 0 {
		t.Fatalf("raw scan totals = %+v, expected non-zero raw rows", rawStillNonZero.Totals)
	}
}

func TestAnalyticsRollupIncrementalUpdatesStatusChangesAndCascades(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()

	link1 := s.createLink(t, func(link *models.CatalogLink) { link.Token = "inc-link-1" })
	link2 := s.createLink(t, func(link *models.CatalogLink) { link.Token = "inc-link-2" })

	buyer := intent.Buyer{SessionHash: "buyer-inc-1"}
	// Record via intent.Record including duplicates (must only increment once).
	for range 2 {
		if err := intent.Record(ctx, link1, buyer, intent.Event{Type: models.EventLinkOpen}); err != nil {
			t.Fatal(err)
		}
		if err := intent.Record(ctx, link1, buyer, intent.Event{Type: models.EventProductView, ProductID: &s.products[0].ID}); err != nil {
			t.Fatal(err)
		}
		if err := intent.Record(ctx, link1, buyer, intent.Event{Type: models.EventAddToCart, ProductID: &s.products[0].ID}); err != nil {
			t.Fatal(err)
		}
		if err := intent.Record(ctx, link1, buyer, intent.Event{Type: models.EventSearch, Query: "taladro"}); err != nil {
			t.Fatal(err)
		}
	}
	// Record on link2 as well so we can test link cascade delete.
	if err := intent.Record(ctx, link2, intent.Buyer{SessionHash: "buyer-inc-2"}, intent.Event{Type: models.EventLinkOpen}); err != nil {
		t.Fatal(err)
	}

	// Create a quote and record quote_submit events in a transaction, matching buyervisit.PlaceQuote.
	var quote models.QuoteRequest
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		quote = models.QuoteRequest{
			WorkspaceID:   s.workspace.ID,
			CatalogLinkID: link1.ID,
			RepMemberID:   link1.CreatedByMemberID,
			BuyerName:     "Buyer Inc",
			BuyerPhone:    "5491112345678",
			Currency:      models.ARS,
			TotalCents:    50_000,
			Status:        models.QuoteNew,
		}
		quote.Items.V = []models.QuoteItem{
			{ProductID: s.products[0].ID},
			{ProductID: s.products[0].ID},
			{ProductID: s.products[1].ID},
		}
		if err := model.Create(txCtx, &quote); err != nil {
			return err
		}
		return intent.RecordQuote(txCtx, link1, buyer, quote.ID, quote.Items.V)
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		t.Fatal(err)
	}

	assertAllParity := func(step string, scopedLinks []models.CatalogLink) {
		t.Helper()
		ids := make([]int64, len(scopedLinks))
		for i, l := range scopedLinks {
			ids[i] = l.ID
		}
		m := intent.NewMetrics(s.workspace.ID, ids, visibleQuotes(s.admin))
		gotA, err := m.Analytics(ctx, rng, scopedLinks, true)
		if err != nil {
			t.Fatalf("%s analytics rollup: %v", step, err)
		}
		wantA, err := m.WithRawScan().Analytics(ctx, rng, scopedLinks, true)
		if err != nil {
			t.Fatalf("%s analytics raw: %v", step, err)
		}
		assertJSONEqual(t, step+" analytics", gotA, wantA)

		gotD, err := m.Dashboard(ctx, now, models.ARS, scopedLinks)
		if err != nil {
			t.Fatalf("%s dashboard rollup: %v", step, err)
		}
		wantD, err := m.WithRawScan().Dashboard(ctx, now, models.ARS, scopedLinks)
		if err != nil {
			t.Fatalf("%s dashboard raw: %v", step, err)
		}
		assertJSONEqual(t, step+" dashboard", gotD, wantD)
	}

	assertAllParity("after-record", []models.CatalogLink{link1, link2})

	// Update quote status (new -> contacted -> closed) and verify rollups stay in sync.
	if err := model.Update(ctx, &quote, db.Values{"status": models.QuoteContacted}); err != nil {
		t.Fatal(err)
	}
	assertAllParity("after-status-contacted", []models.CatalogLink{link1, link2})

	if err := model.Update(ctx, &quote, db.Values{"status": models.QuoteClosed}); err != nil {
		t.Fatal(err)
	}
	assertAllParity("after-status-closed", []models.CatalogLink{link1, link2})

	// Delete a product (cascades catalog_events with that product_id and daily_product_views).
	if err := model.Delete(ctx, &s.products[0]); err != nil {
		t.Fatal(err)
	}
	assertAllParity("after-product-delete", []models.CatalogLink{link1, link2})

	// Delete link2 (cascades catalog_events and all rollups for link2).
	if err := model.Delete(ctx, &link2); err != nil {
		t.Fatal(err)
	}
	assertAllParity("after-link-delete", []models.CatalogLink{link1})
}

func TestAnalyticsRollupMigrationBackfill(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()

	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "backfill-link" })

	// Simulate a pre-migration database by dropping the rollup tables and triggers,
	// inserting historical catalog_events and quote_requests, then running the migration.
	dropStmts := []string{
		"DROP TRIGGER IF EXISTS catalog_events_ai_event_counts",
		"DROP TRIGGER IF EXISTS catalog_events_ad_event_counts",
		"DROP TRIGGER IF EXISTS catalog_events_ai_product_views",
		"DROP TRIGGER IF EXISTS catalog_events_ad_product_views",
		"DROP TRIGGER IF EXISTS catalog_events_ai_sessions",
		"DROP TRIGGER IF EXISTS catalog_events_ad_sessions",
		"DROP TRIGGER IF EXISTS quote_requests_ai_daily_rollups",
		"DROP TRIGGER IF EXISTS quote_requests_au_daily_rollups",
		"DROP TRIGGER IF EXISTS quote_requests_au_daily_product_quotes",
		"DROP TRIGGER IF EXISTS quote_requests_ad_daily_rollups",
		"DROP TABLE IF EXISTS daily_product_quotes",
		"DROP TABLE IF EXISTS daily_quote_rollups",
		"DROP TABLE IF EXISTS daily_sessions",
		"DROP TABLE IF EXISTS daily_product_views",
		"DROP TABLE IF EXISTS daily_event_counts",
	}
	for _, stmt := range dropStmts {
		if _, err := db.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	loc := intent.Location()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	today := intent.DayStart(now)
	beforeMidnight := today.Add(-time.Minute).UTC()
	atMidnight := today.UTC()

	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "bf-1", beforeMidnight)
	seedIntentEvent(t, s, link, &s.products[0], models.EventProductView, "bf-1", beforeMidnight)
	seedIntentEvent(t, s, link, &s.products[1], models.EventProductView, "bf-2", atMidnight)
	seedIntentEvent(t, s, link, &s.products[1], models.EventAddToCart, "bf-2", atMidnight)
	seedIntentEvent(t, s, link, nil, models.EventSearch, "bf-2", atMidnight)

	s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.TotalCents = 12_500
		q.Currency = models.ARS
		q.Status = models.QuoteContacted
		q.CreatedAt = beforeMidnight
		q.UpdatedAt = beforeMidnight
		q.Items.V = []models.QuoteItem{
			{ProductID: s.products[0].ID},
			{ProductID: s.products[0].ID},
			{ProductID: s.products[1].ID},
		}
	})
	s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.TotalCents = 0
		q.Currency = models.ARS
		q.Status = models.QuoteNew
		q.CreatedAt = atMidnight
		q.UpdatedAt = atMidnight
		q.Items.V = nil
	})

	// Run the rollup migration to recreate tables, backfill historical rows, and re-attach triggers.
	var found bool
	for _, mig := range migrations.All {
		if mig.Name == "2026_12_20_100300_create_analytics_daily_rollups_tables" {
			found = true
			if err := mig.Run(ctx); err != nil {
				t.Fatalf("backfill migration failed: %v", err)
			}
			break
		}
	}
	if !found {
		t.Fatal("rollup migration not found in migrations.All")
	}

	rng, err := intent.ParseRange(today.AddDate(0, 0, -7).Format(time.DateOnly), today.Format(time.DateOnly), now)
	if err != nil {
		t.Fatal(err)
	}
	m := intent.NewMetrics(s.workspace.ID, []int64{link.ID}, visibleQuotes(s.admin))

	gotA, err := m.Analytics(ctx, rng, []models.CatalogLink{link}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantA, err := m.WithRawScan().Analytics(ctx, rng, []models.CatalogLink{link}, true)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "backfill analytics", gotA, wantA)

	gotD, err := m.Dashboard(ctx, now, models.ARS, []models.CatalogLink{link})
	if err != nil {
		t.Fatal(err)
	}
	wantD, err := m.WithRawScan().Dashboard(ctx, now, models.ARS, []models.CatalogLink{link})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "backfill dashboard", gotD, wantD)

	// Confirm post-migration writes also update the backfilled rollups cleanly.
	if err := intent.Record(ctx, link, intent.Buyer{SessionHash: "bf-3"}, intent.Event{Type: models.EventLinkOpen}); err != nil {
		t.Fatal(err)
	}
	rngToday, err := intent.ParseRange(today.AddDate(0, 0, -7).Format(time.DateOnly), intent.DayStart(time.Now()).Format(time.DateOnly), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	gotAfter, err := m.Analytics(ctx, rngToday, []models.CatalogLink{link}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantAfter, err := m.WithRawScan().Analytics(ctx, rngToday, []models.CatalogLink{link}, true)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "post-backfill analytics", gotAfter, wantAfter)
}
