package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/intent"
	"app/models"
)

// The analytics series buckets UTC-stored timestamps into Argentina
// calendar days (UTC-3): 02:30 UTC is still yesterday locally and
// 03:30 UTC is already today. Deltas against a pre-seed baseline keep
// the assertions independent of the setup's own seeded activity. The
// HTTP shape of the same prop is covered by the analytics page tests.
func TestAnalyticsSeriesBucketsArgentinaMidnightEdge(t *testing.T) {
	s := newAnalyticsSetup(t)
	ctx := s.client.Context()

	arNow := s.now.In(intent.Location())
	yesterday := arNow.AddDate(0, 0, -1)
	rng, err := intent.ParseRange(yesterday.Format(time.DateOnly), arNow.Format(time.DateOnly), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	metrics := intent.NewMetrics(s.workspace.ID, []int64{s.repLink.ID}, visibleQuotes(s.admin))
	series := func() []intent.DailyPoint {
		report, err := metrics.Analytics(ctx, rng, []models.CatalogLink{s.repLink}, false)
		if err != nil {
			t.Fatal(err)
		}
		return report.Series
	}

	before := series()
	if len(before) != 2 {
		t.Fatalf("series len = %d, want 2", len(before))
	}
	yesterdayOpens, yesterdayQuotes, todayOpens := before[0].Opens, before[0].Quotes, before[1].Opens

	seedOpen := func(at time.Time) {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: s.repLink.ID,
			EventType: models.EventLinkOpen, SessionHash: "edge-" + at.Format("150405"),
			OccurredAt: at,
		}
		event.Metadata.V = map[string]string{}
		if err := model.Create(ctx, &event); err != nil {
			t.Fatal(err)
		}
	}
	// Today 02:30 UTC = yesterday 23:30 local; today 03:30 UTC = today 00:30 local.
	seedOpen(time.Date(arNow.Year(), arNow.Month(), arNow.Day(), 2, 30, 0, 0, time.UTC))
	seedOpen(time.Date(arNow.Year(), arNow.Month(), arNow.Day(), 3, 30, 0, 0, time.UTC))
	// Today 01:00 UTC = yesterday 22:00 local.
	s.client.Create(factories.QuoteRequest.For("catalog_link", s.repLink), func(q *models.QuoteRequest) {
		q.CreatedAt = time.Date(arNow.Year(), arNow.Month(), arNow.Day(), 1, 0, 0, 0, time.UTC)
	})

	after := series()
	if got := after[0].Opens; got != yesterdayOpens+1 {
		t.Errorf("series.0.opens = %d, want %d", got, yesterdayOpens+1)
	}
	if got := after[0].Quotes; got != yesterdayQuotes+1 {
		t.Errorf("series.0.quotes = %d, want %d", got, yesterdayQuotes+1)
	}
	if got := after[1].Opens; got != todayOpens+1 {
		t.Errorf("series.1.opens = %d, want %d", got, todayOpens+1)
	}
}
