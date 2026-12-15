package feature_test

import (
	"fmt"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

// The analytics series buckets UTC-stored timestamps into Argentina
// calendar days (UTC-3): 02:30 UTC is still yesterday locally and
// 03:30 UTC is already today. Deltas against a pre-seed baseline keep
// the assertions independent of the setup's own seeded activity.
func TestAnalyticsSeriesBucketsArgentinaMidnightEdge(t *testing.T) {
	s := newAnalyticsSetup(t)
	admin := s.client.ActingAs(s.admin.User)

	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		loc = time.FixedZone("ART", -3*60*60)
	}
	arNow := s.now.In(loc)
	yesterday := arNow.AddDate(0, 0, -1)
	url := fmt.Sprintf("%s?from=%s&to=%s", s.url,
		yesterday.Format("2006-01-02"), arNow.Format("2006-01-02"))

	series := func() []map[string]any {
		return admin.Get(url).AssertOK().Prop[[]map[string]any]("series")
	}
	count := func(rows []map[string]any, i int, key string) int {
		return int(rows[i][key].(float64))
	}

	before := series()
	if len(before) != 2 {
		t.Fatalf("series len = %d, want 2", len(before))
	}
	yesterdayOpens, yesterdayQuotes, todayOpens := count(before, 0, "opens"), count(before, 0, "quotes"), count(before, 1, "opens")

	seedOpen := func(at time.Time) {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: s.repLink.ID,
			EventType: models.EventLinkOpen, SessionHash: "edge-" + at.Format("150405"),
			OccurredAt: at,
		}
		event.Metadata.V = map[string]string{}
		if err := model.Create(s.client.Context(), &event); err != nil {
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
	if got := count(after, 0, "opens"); got != yesterdayOpens+1 {
		t.Errorf("series.0.opens = %d, want %d", got, yesterdayOpens+1)
	}
	if got := count(after, 0, "quotes"); got != yesterdayQuotes+1 {
		t.Errorf("series.0.quotes = %d, want %d", got, yesterdayQuotes+1)
	}
	if got := count(after, 1, "opens"); got != todayOpens+1 {
		t.Errorf("series.1.opens = %d, want %d", got, todayOpens+1)
	}
}
