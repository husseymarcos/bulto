package feature_test

import (
	"context"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/migrations"
	"app/intent"
	"app/models"
)

func TestAnalyticsAndDashboardMatchTheStoredRows(t *testing.T) {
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

	want := newOracle(t, ctx, s.admin, links).analytics(rng30d).Totals
	if want != (intent.Totals{Opens: 3, ProductViews: 3, AddToCart: 1, Searches: 1, Quotes: 4, Sessions: 4}) {
		t.Fatalf("oracle totals = %+v, want the seeded activity", want)
	}
	assertMatchesOracle(t, ctx, "admin 30d", s.admin, links, rng30d, now)
	assertMatchesOracle(t, ctx, "admin 2d", s.admin, links, rng2d, now)
	assertMatchesOracle(t, ctx, "admin single link", s.admin, repLinks, rng30d, now)
	assertMatchesOracle(t, ctx, "rep", s.rep, repLinks, rng30d, now)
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

	assertAllParity := func(step string, links []models.CatalogLink) {
		t.Helper()
		assertMatchesOracle(t, ctx, step, s.admin, links, rng, now)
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
	links := []models.CatalogLink{link}
	assertMatchesOracle(t, ctx, "backfill", s.admin, links, rng, now)

	// Confirm post-migration writes also update the backfilled rollups cleanly.
	if err := intent.Record(ctx, link, intent.Buyer{SessionHash: "bf-3"}, intent.Event{Type: models.EventLinkOpen}); err != nil {
		t.Fatal(err)
	}
	rngToday, err := intent.ParseRange(today.AddDate(0, 0, -7).Format(time.DateOnly), intent.DayStart(time.Now()).Format(time.DateOnly), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	assertMatchesOracle(t, ctx, "post-backfill", s.admin, links, rngToday, time.Now())
}
