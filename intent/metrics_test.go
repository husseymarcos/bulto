package intent

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"app/models"
)

// The home rollup buckets lean quote rows by Argentina calendar day:
// the current week starts exactly at weekAgo, the window end at
// tomorrow is excluded, quotes before the 30-day series only feed the
// previous-series total (never statuses or breakdowns), and foreign
// currency or zero-value quotes count as orders without adding value.
func TestRollupDashboardBucketsQuotes(t *testing.T) {
	loc := Location()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	windows := dashboardWindowsFor(now)
	if got := windows.tomorrow.Format(time.DateOnly); got != "2026-06-16" {
		t.Fatalf("tomorrow = %s, want 2026-06-16", got)
	}
	if got := windows.weekAgo.Format(time.DateOnly); got != "2026-06-09" {
		t.Fatalf("weekAgo = %s, want 2026-06-09", got)
	}
	if got := windows.seriesStart.Format(time.DateOnly); got != "2026-05-17" {
		t.Fatalf("seriesStart = %s, want 2026-05-17", got)
	}
	if got := windows.activityStart.Format(time.DateOnly); got != "2026-04-28" {
		t.Fatalf("activityStart = %s, want 2026-04-28", got)
	}

	quoteAt := func(at time.Time, cents int64, currency models.Currency, status models.QuoteStatus, repID, linkID int64) models.QuoteRequest {
		return models.QuoteRequest{
			CreatedAt: at, TotalCents: cents, Currency: currency, Status: status,
			RepMemberID: repID, CatalogLinkID: linkID,
		}
	}
	quotes := []models.QuoteRequest{
		quoteAt(windows.weekAgo, 10_000, models.ARS, models.QuoteNew, 1, 1),                         // current week, first instant
		quoteAt(windows.weekAgo.Add(-time.Minute), 30_000, models.ARS, models.QuoteContacted, 1, 1), // previous week
		quoteAt(windows.tomorrow, 99_900, models.ARS, models.QuoteNew, 1, 1),                        // excluded: window end
		quoteAt(now.Add(-time.Hour), 50_000, models.USD, models.QuoteClosed, 2, 2),                  // counts, no value
		quoteAt(now.Add(-2*time.Hour), 0, models.ARS, models.QuoteNew, 1, 1),                        // counts, no value
		quoteAt(windows.activityStart, 7_000, models.ARS, models.QuoteNew, 1, 1),                    // activity week 0, previous series
		quoteAt(windows.activityStart.AddDate(0, 0, 7), 9_000, models.ARS, models.QuoteNew, 1, 1),   // activity week 1, previous series
		quoteAt(windows.seriesStart, 11_000, models.ARS, models.QuoteContacted, 2, 2),               // series day 0
	}

	weekEvents := make([]WeekActivity, dashboardActivityWeeks)
	for i := range weekEvents {
		weekEvents[i].Start = windows.activityStart.AddDate(0, 0, 7*i)
	}
	weekEvents[0].Opens = 1
	weekEvents[6].Opens = 5
	weekEvents[6].Views = 9

	dash := rollupDashboard(quotes, weekEvents, 2, 2, models.ARS,
		map[int64]string{1: "Rep Uno", 2: "Rep Dos"},
		map[int64]string{1: "Enlace Uno", 2: "Enlace Dos"}, windows)

	if dash.KPIs.Quotes != (KPI{Current: 3, Previous: 1}) {
		t.Errorf("quotes KPI = %+v, want {3 1}", dash.KPIs.Quotes)
	}
	if dash.KPIs.Conversion != (KPI{Current: 150, Previous: 50}) {
		t.Errorf("conversion KPI = %+v, want {150 50}", dash.KPIs.Conversion)
	}
	if dash.KPIs.Average != (KPI{Current: 10_000, Previous: 30_000}) {
		t.Errorf("average KPI = %+v, want {10000 30000}", dash.KPIs.Average)
	}
	if dash.Revenue.Currency != models.ARS || dash.Revenue.TotalCents != 51_000 || dash.Revenue.PreviousCents != 16_000 {
		t.Errorf("revenue = %+v, want ARS total 51000 previous 16000", dash.Revenue)
	}
	if len(dash.Revenue.Points) != 30 {
		t.Fatalf("revenue points = %d, want 30", len(dash.Revenue.Points))
	}
	wantPoints := map[int]int64{0: 11_000, 22: 30_000, 23: 10_000}
	for index, cents := range wantPoints {
		if got := dash.Revenue.Points[index].TotalCents; got != cents {
			t.Errorf("points[%d] = %d, want %d", index, got, cents)
		}
	}
	if got := dash.Revenue.Points[29].Date; got != "2026-06-15" {
		t.Errorf("points[29].date = %s, want 2026-06-15", got)
	}
	wantStatuses := []Share{
		{Label: "new", Quotes: 2},
		{Label: "contacted", Quotes: 2},
		{Label: "closed", Quotes: 1},
	}
	if len(dash.Statuses) != len(wantStatuses) {
		t.Fatalf("statuses = %+v, want %+v", dash.Statuses, wantStatuses)
	}
	for i, want := range wantStatuses {
		if dash.Statuses[i] != want {
			t.Errorf("statuses[%d] = %+v, want %+v", i, dash.Statuses[i], want)
		}
	}
	wantWeekQuotes := []int64{1, 1, 1, 0, 0, 1, 3}
	if len(dash.Activity) != len(wantWeekQuotes) {
		t.Fatalf("activity = %+v, want %d weeks", dash.Activity, len(wantWeekQuotes))
	}
	for i, want := range wantWeekQuotes {
		if dash.Activity[i].Quotes != want {
			t.Errorf("activity[%d].quotes = %d, want %d", i, dash.Activity[i].Quotes, want)
		}
	}
	if dash.Activity[6].Start != "2026-06-09" || dash.Activity[6].Opens != 5 || dash.Activity[6].Views != 9 {
		t.Errorf("activity[6] = %+v, want start 2026-06-09 with 5 opens and 9 views", dash.Activity[6])
	}
	if len(dash.ByRep) != 2 || dash.ByRep[0] != (Share{Label: "Rep Uno", Quotes: 3}) || dash.ByRep[1] != (Share{Label: "Rep Dos", Quotes: 2}) {
		t.Errorf("by_rep = %+v, want Rep Uno 3 ahead of Rep Dos 2", dash.ByRep)
	}
	if len(dash.ByLink) != 2 || dash.ByLink[0] != (Share{Label: "Enlace Uno", Quotes: 3}) || dash.ByLink[1] != (Share{Label: "Enlace Dos", Quotes: 2}) {
		t.Errorf("by_link = %+v, want Enlace Uno 3 ahead of Enlace Dos 2", dash.ByLink)
	}
}

func TestTopSharesBucketsTheTailAsOtros(t *testing.T) {
	got := topShares(
		map[int64]int64{1: 10, 2: 9, 3: 8, 4: 7, 5: 6, 6: 5},
		map[int64]string{1: "A", 2: "B", 3: "C", 4: "D", 5: "E", 6: "F"},
	)
	want := []Share{
		{Label: "A", Quotes: 10},
		{Label: "B", Quotes: 9},
		{Label: "C", Quotes: 8},
		{Label: "Otros", Quotes: 18},
	}
	if len(got) != len(want) {
		t.Fatalf("topShares = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("topShares[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	exact := topShares(map[int64]int64{1: 4, 2: 3, 3: 2, 4: 1}, map[int64]string{1: "A", 2: "B", 3: "C", 4: "D"})
	if len(exact) != 4 || exact[3].Label != "D" {
		t.Errorf("exactly four rows = %+v, want four rows with no Otros tail", exact)
	}

	tied := topShares(map[int64]int64{1: 5, 2: 5, 3: 5}, map[int64]string{1: "Beta", 2: "Alfa"})
	wantTied := []Share{
		{Label: "Alfa", Quotes: 5},
		{Label: "Beta", Quotes: 5},
		{Label: "Sin nombre", Quotes: 5},
	}
	if len(tied) != len(wantTied) {
		t.Fatalf("tied topShares = %+v, want %+v", tied, wantTied)
	}
	for i := range wantTied {
		if tied[i] != wantTied[i] {
			t.Errorf("tied topShares[%d] = %+v, want %+v", i, tied[i], wantTied[i])
		}
	}
}

func TestDashboardNamesPreferClientLabels(t *testing.T) {
	links := []models.CatalogLink{
		{
			ID: 1, Title: "Title", ClientLabel: new("Label"), CreatedByMemberID: 9,
			CreatedByMember: &models.WorkspaceMember{User: &models.User{Name: "Ana"}},
		},
		{ID: 2, Title: "Other", CreatedByMemberID: 9},
	}
	repNames, linkNames := dashboardNames(links)
	if linkNames[1] != "Label" || linkNames[2] != "Other" {
		t.Errorf("link names = %v, want the client label to win over the title", linkNames)
	}
	if repNames[9] != "Ana" {
		t.Errorf("rep names = %v, want Ana for member 9", repNames)
	}
}

// Location must hand back one cached zone: LoadLocation re-reads tzdata
// per call and DayStart runs once per quote row in DailySeries, so a
// fresh load per call was the bucketing loop's whole cost. DayStart
// bucketing itself (UTC instant -> Argentina calendar day) is pinned
// either side of local midnight.
func TestLocationIsCachedAndDayStartBuckets(t *testing.T) {
	if Location() != Location() {
		t.Fatal("Location() must return the cached zone, not reload it per call")
	}

	// 02:30 UTC is still the previous evening in UTC-3.
	beforeMidnight := time.Date(2026, 6, 15, 2, 30, 0, 0, time.UTC)
	if got := DayStart(beforeMidnight); got.Format(time.DateOnly) != "2026-06-14" ||
		!got.Equal(time.Date(2026, 6, 14, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("DayStart(2026-06-15T02:30Z) = %s (%s), want start of 2026-06-14 ART",
			got.Format(time.DateTime), got.UTC().Format(time.DateTime))
	}

	// 03:00 UTC is exactly local midnight.
	atMidnight := time.Date(2026, 6, 15, 3, 0, 0, 0, time.UTC)
	if got := DayStart(atMidnight); !got.Equal(atMidnight) {
		t.Errorf("DayStart(2026-06-15T03:00Z) = %s, want itself", got.Format(time.DateTime))
	}
	if again := DayStart(DayStart(beforeMidnight)); !again.Equal(DayStart(beforeMidnight)) {
		t.Errorf("DayStart not idempotent: %s vs %s", again.Format(time.DateTime), DayStart(beforeMidnight).Format(time.DateTime))
	}
}

func TestParseRangeReturnsTypedRangeError(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

	_, err := ParseRange("2026-13-40", "", now)
	var rangeErr *RangeError
	if !errors.As(err, &rangeErr) {
		t.Fatalf("ParseRange error = %T %v, want *RangeError", err, err)
	}
	if rangeErr.Field != "from" || rangeErr.Message != "Usá el formato AAAA-MM-DD." {
		t.Errorf("range error = %+v, want from with the format message", rangeErr)
	}

	_, err = ParseRange("", "not-a-date", now)
	if !errors.As(err, &rangeErr) || rangeErr.Field != "to" {
		t.Errorf("ParseRange to error = %v, want *RangeError on field to", err)
	}
}

func TestReadModelsCarryTheirJSONTags(t *testing.T) {
	cases := []struct {
		name string
		got  any
		want string
	}{
		{
			"counts",
			Counts{Opens: 1, ProductViews: 2, AddToCart: 3, Searches: 4, Sessions: 5},
			`{"opens":1,"product_views":2,"add_to_cart":3,"searches":4,"sessions":5}`,
		},
		{
			"totals",
			TotalsFrom(Counts{Opens: 1, ProductViews: 2, AddToCart: 3, Searches: 4, Sessions: 5}, 6),
			`{"opens":1,"product_views":2,"add_to_cart":3,"searches":4,"quotes":6,"sessions":5}`,
		},
		{
			"daily point",
			DailyPoint{Date: "2026-06-15", Opens: 1, ProductViews: 2, AddToCart: 3, Searches: 4, Quotes: 5},
			`{"date":"2026-06-15","opens":1,"product_views":2,"add_to_cart":3,"searches":4,"quotes":5}`,
		},
		{
			"product activity",
			ProductActivity{ProductID: 7, SKU: "SKU-1", Name: "Taladro", StockStatus: "in_stock", Views: 8, Quotes: 9},
			`{"product_id":7,"sku":"SKU-1","name":"Taladro","stock_status":"in_stock","views":8,"quotes":9}`,
		},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.got)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != tc.want {
			t.Errorf("%s JSON = %s, want %s", tc.name, raw, tc.want)
		}
	}
}
