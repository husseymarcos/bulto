package feature_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/intent"
	"app/models"
)

func TestAnalyticsReportTotalsLinksAndReps(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "combined-rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "combined-other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})
	rng := intent.Range{
		Start: intent.DayStart(time.Now()).AddDate(0, 0, -7),
		End:   intent.DayStart(time.Now()).AddDate(0, 0, 1),
	}
	at := rng.Start.Add(2 * time.Hour)

	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "s2", at)
	seedIntentEvent(t, s, otherLink, nil, models.EventLinkOpen, "o1", at)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "v1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventSearch, "s1", at)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "old", rng.Start.Add(-time.Hour))

	quoteOn := func(link models.CatalogLink, product models.Product) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.CreatedAt = at
			q.Items.V = []models.QuoteItem{{ProductID: product.ID}}
		})
	}
	quoteOn(repLink, s.products[0])
	quoteOn(otherLink, s.products[1])

	metrics := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID, otherLink.ID}, visibleQuotes(s.admin))
	report, err := metrics.Analytics(ctx, rng, []models.CatalogLink{repLink, otherLink}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := intent.Totals{Opens: 3, ProductViews: 1, Searches: 1, Quotes: 2, Sessions: 4}
	if report.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v", report.Totals, wantTotals)
	}
	if len(report.ByLink) != 2 {
		t.Fatalf("by_link rows = %d, want 2", len(report.ByLink))
	}
	if report.ByLink[0].LinkID != repLink.ID || report.ByLink[0].Opens != 2 || report.ByLink[0].Quotes != 1 {
		t.Fatalf("by_link[0] = %+v, want the rep link first with 2 opens and 1 quote", report.ByLink[0])
	}
	if report.ByLink[1].LinkID != otherLink.ID || report.ByLink[1].Opens != 1 || report.ByLink[1].Quotes != 1 {
		t.Fatalf("by_link[1] = %+v, want the other link with 1 open and 1 quote", report.ByLink[1])
	}
	repUser, err := model.Find[models.User](ctx, s.rep.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if report.ByLink[0].RepName != repUser.Name || report.ByLink[0].RepMemberID != s.rep.ID {
		t.Fatalf("by_link[0] rep = %q/%d, want %q/%d", report.ByLink[0].RepName, report.ByLink[0].RepMemberID, repUser.Name, s.rep.ID)
	}
	if len(report.ByRep) != 2 || report.ByRep[0].MemberID != s.rep.ID || report.ByRep[0].Opens != 2 || report.ByRep[0].Quotes != 1 ||
		report.ByRep[1].MemberID != s.otherRep.ID || report.ByRep[1].Opens != 1 || report.ByRep[1].Quotes != 1 {
		t.Fatalf("by_rep = %+v, want rep (2 opens, 1 quote) ahead of the other rep (1, 1)", report.ByRep)
	}

	empty := intent.NewMetrics(s.workspace.ID, []int64{}, visibleQuotes(s.admin))
	zero, err := empty.Analytics(ctx, rng, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if zero.Totals != (intent.Totals{}) || len(zero.ByLink) != 0 || len(zero.ByRep) != 0 {
		t.Fatalf("empty link set report = %+v, want zero totals and no breakdowns", zero)
	}
	if len(zero.Series) != 8 || zero.Series[3] != (intent.DailyPoint{Date: zero.Series[3].Date}) {
		t.Fatalf("empty link set series = %+v, want eight zero-filled days", zero.Series)
	}
}

func TestAnalyticsReportQuoteTalliesRespectScopeDedupAndNullItems(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "tally-rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "tally-other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})
	rng := intent.Range{
		Start: intent.DayStart(time.Now()).AddDate(0, 0, -7),
		End:   intent.DayStart(time.Now()).AddDate(0, 0, 1),
	}
	at := rng.Start.Add(2 * time.Hour)

	quote := func(link models.CatalogLink, repMemberID int64, items []models.QuoteItem) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.CreatedAt = at
			q.RepMemberID = repMemberID
			q.Items.V = items
		})
	}
	item := func(product models.Product) models.QuoteItem {
		return models.QuoteItem{ProductID: product.ID}
	}
	quote(repLink, s.rep.ID, []models.QuoteItem{item(s.products[0]), item(s.products[0]), item(s.products[1])})
	quote(repLink, s.otherRep.ID, []models.QuoteItem{item(s.products[1]), item(s.products[2])})
	quote(otherLink, s.otherRep.ID, []models.QuoteItem{item(s.products[2])})
	quote(repLink, s.rep.ID, nil)
	for i := range s.products[:3] {
		seedIntentEvent(t, s, repLink, &s.products[i], models.EventProductView, "view-"+s.products[i].SKU, at)
	}

	admin := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID, otherLink.ID}, visibleQuotes(s.admin))
	report, err := admin.Analytics(ctx, rng, []models.CatalogLink{repLink, otherLink}, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.Quotes != 4 {
		t.Fatalf("admin totals.quotes = %d, want 4", report.Totals.Quotes)
	}
	quotesByLink := map[int64]int64{}
	for _, row := range report.ByLink {
		quotesByLink[row.LinkID] = row.Quotes
	}
	if quotesByLink[repLink.ID] != 3 || quotesByLink[otherLink.ID] != 1 {
		t.Fatalf("admin quotes by link = %v, want 3 on the rep link and 1 on the other", quotesByLink)
	}
	quotesByRep := map[int64]int64{}
	for _, row := range report.ByRep {
		quotesByRep[row.MemberID] = row.Quotes
	}
	if quotesByRep[s.rep.ID] != 2 || quotesByRep[s.otherRep.ID] != 2 {
		t.Fatalf("admin quotes by rep = %v, want 2 and 2", quotesByRep)
	}
	quotesByProduct := map[int64]int64{}
	for _, row := range report.TopProducts {
		quotesByProduct[row.ProductID] = row.Quotes
		if row.Views != 1 {
			t.Fatalf("top product %+v views = %d, want the one seeded view", row, row.Views)
		}
	}
	wantProducts := map[int64]int64{
		s.products[0].ID: 1,
		s.products[1].ID: 2,
		s.products[2].ID: 2,
	}
	if len(quotesByProduct) != len(wantProducts) {
		t.Fatalf("admin quotes by product = %v, want %v", quotesByProduct, wantProducts)
	}
	for id, want := range wantProducts {
		if quotesByProduct[id] != want {
			t.Fatalf("admin quotes by product = %v, want %v", quotesByProduct, wantProducts)
		}
	}

	rep := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	repReport, err := rep.Analytics(ctx, rng, []models.CatalogLink{repLink}, false)
	if err != nil {
		t.Fatal(err)
	}
	if repReport.Totals.Quotes != 2 || len(repReport.ByLink) != 1 || repReport.ByLink[0].Quotes != 2 ||
		repReport.ByLink[0].RepMemberID != s.rep.ID {
		t.Fatalf("rep report = %+v / %+v, want only the rep's 2 quotes on the rep link", repReport.Totals, repReport.ByLink)
	}
	if repReport.ByRep != nil || repReport.TopProducts != nil || repReport.ZeroQuoteProducts != nil {
		t.Fatalf("rep report admin sections = %+v, want nil for non-admins", repReport)
	}
}

// The trend series buckets events and quotes by Argentina calendar day
// (a 23:30 ART view is already tomorrow in UTC), zero-fills quiet days,
// and stays inside the caller's link set.
func TestAnalyticsDailySeriesBucketsArgentinaDaysAndScopesLinks(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "series-rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "series-other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})

	loc := intent.Location()
	today := intent.DayStart(time.Now())
	from := today.AddDate(0, 0, -2)
	rng, err := intent.ParseRange(from.Format(time.DateOnly), today.Format(time.DateOnly), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	day2 := today.AddDate(0, 0, -1)
	lateDay2 := time.Date(day2.Year(), day2.Month(), day2.Day(), 23, 30, 0, 0, loc)
	earlyToday := time.Date(today.Year(), today.Month(), today.Day(), 0, 30, 0, 0, loc)

	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "d1", from.Add(2*time.Hour))
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "d2", lateDay2)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventAddToCart, "d3", earlyToday)
	seedIntentEvent(t, s, otherLink, nil, models.EventLinkOpen, "o1", earlyToday)
	seedIntentEvent(t, s, otherLink, nil, models.EventSearch, "o1", earlyToday)

	quoteOn := func(link models.CatalogLink, at time.Time) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.CreatedAt = at
		})
	}
	quoteOn(repLink, lateDay2)
	quoteOn(otherLink, earlyToday)

	admin := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID, otherLink.ID}, visibleQuotes(s.admin))
	report, err := admin.Analytics(ctx, rng, []models.CatalogLink{repLink, otherLink}, true)
	if err != nil {
		t.Fatal(err)
	}
	series := report.Series
	if len(series) != 3 {
		t.Fatalf("series points = %d, want one per day in range", len(series))
	}
	want := []intent.DailyPoint{
		{Date: from.Format(time.DateOnly), Opens: 1},
		{Date: day2.Format(time.DateOnly), ProductViews: 1, Quotes: 1},
		{Date: today.Format(time.DateOnly), Opens: 1, AddToCart: 1, Searches: 1, Quotes: 1},
	}
	for i := range want {
		if series[i] != want[i] {
			t.Fatalf("series[%d] = %+v, want %+v", i, series[i], want[i])
		}
	}
	if report.Totals.Opens != 2 || report.Totals.ProductViews != 1 || report.Totals.AddToCart != 1 || report.Totals.Searches != 1 {
		t.Fatalf("totals = %+v, want 2 opens, 1 view, 1 cart add, 1 search", report.Totals)
	}

	rep := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	repReport, err := rep.Analytics(ctx, rng, []models.CatalogLink{repLink}, false)
	if err != nil {
		t.Fatal(err)
	}
	repSeries := repReport.Series
	if repSeries[2].Opens != 0 || repSeries[2].Searches != 0 || repSeries[2].Quotes != 0 ||
		repSeries[2].AddToCart != 1 || repSeries[1].ProductViews != 1 {
		t.Fatalf("rep series = %+v, want only the rep link's own activity", repSeries)
	}

	empty := intent.NewMetrics(s.workspace.ID, []int64{}, visibleQuotes(s.admin))
	zeroReport, err := empty.Analytics(ctx, rng, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(zeroReport.Series) != 3 || zeroReport.Series[1] != (intent.DailyPoint{Date: day2.Format(time.DateOnly)}) {
		t.Fatalf("empty link set series = %+v, want three zero-filled days", zeroReport.Series)
	}
}

// The merged grouped scan must bucket events and quotes by Argentina
// calendar day on both sides of local midnight: 23:59:59 local (02:59:59
// UTC) still belongs to the previous day, and exactly 00:00 local
// (03:00 UTC) opens the next one. Totals, the per-day series, and the
// admin product signals all have to agree with that bucketing.
func TestAnalyticsReportBucketsLocalMidnightBoundary(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "midnight-boundary-link" })

	today := intent.DayStart(time.Now())
	yesterday := today.AddDate(0, 0, -1)
	beforeMidnight := today.Add(-time.Second) // 23:59:59 local yesterday
	atMidnight := today                       // 00:00:00 local today

	rng, err := intent.ParseRange(yesterday.Format(time.DateOnly), today.Format(time.DateOnly), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "pre-open", beforeMidnight)
	seedIntentEvent(t, s, repLink, nil, models.EventLinkOpen, "post-open", atMidnight)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "pre-view", beforeMidnight)
	seedIntentEvent(t, s, repLink, &s.products[0], models.EventProductView, "post-view", atMidnight)

	quoteAt := func(at time.Time) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", repLink), func(q *models.QuoteRequest) {
			q.CreatedAt = at
			q.Items.V = []models.QuoteItem{{ProductID: s.products[0].ID}}
		})
	}
	quoteAt(beforeMidnight)
	quoteAt(atMidnight)

	admin := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.admin))
	report, err := admin.Analytics(ctx, rng, []models.CatalogLink{repLink}, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.Opens != 2 || report.Totals.ProductViews != 2 || report.Totals.Quotes != 2 {
		t.Fatalf("totals = %+v, want 2 opens, 2 views, 2 quotes", report.Totals)
	}
	wantSeries := []intent.DailyPoint{
		{Date: yesterday.Format(time.DateOnly), Opens: 1, ProductViews: 1, Quotes: 1},
		{Date: today.Format(time.DateOnly), Opens: 1, ProductViews: 1, Quotes: 1},
	}
	if len(report.Series) != len(wantSeries) {
		t.Fatalf("series = %+v, want %+v", report.Series, wantSeries)
	}
	for i := range wantSeries {
		if report.Series[i] != wantSeries[i] {
			t.Fatalf("series[%d] = %+v, want %+v", i, report.Series[i], wantSeries[i])
		}
	}
	if len(report.TopProducts) != 1 || report.TopProducts[0].ProductID != s.products[0].ID ||
		report.TopProducts[0].Views != 2 || report.TopProducts[0].Quotes != 2 {
		t.Fatalf("top products = %+v, want product 0 with 2 views and 2 quotes", report.TopProducts)
	}
}

func TestAnalyticsAndDashboardIndexQueryPlans(t *testing.T) {
	if os.Getenv("DATABASE_URL") != "" && !strings.HasPrefix(os.Getenv("DATABASE_URL"), "sqlite:") {
		t.Skip("SQLite EXPLAIN QUERY PLAN check")
	}

	s := newLinksSetup(t)
	ctx := s.client.Context()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "plan-rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "plan-other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})

	type planRow struct {
		ID     int    `db:"id"`
		Parent int    `db:"parent"`
		Notuse int    `db:"notused"`
		Detail string `db:"detail"`
	}
	planText := func(query string, args ...any) string {
		rows, err := db.Select[planRow](ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("EXPLAIN QUERY PLAN failed: %v", err)
		}
		var details []string
		for _, r := range rows {
			details = append(details, r.Detail)
		}
		return strings.Join(details, "\n")
	}

	start := "2026-05-16 03:00:00"
	end := "2026-06-16 03:00:00"

	recentPlan := planText(
		`SELECT * FROM catalog_events
		 WHERE workspace_id = ? AND catalog_link_id IN (?, ?)
		   AND occurred_at >= ? AND occurred_at < ?
		   AND event_type IN (?, ?)
		 ORDER BY occurred_at DESC, id DESC LIMIT 20`,
		s.workspace.ID, repLink.ID, otherLink.ID, start, end, "link_open", "product_view",
	)
	if !strings.Contains(recentPlan, "catalog_events_workspace_id_occurred_at_id_catalog_link_id_event_type_index") {
		t.Errorf("recent() did not use the occurred_at+id index:\n%s", recentPlan)
	}
	if strings.Contains(recentPlan, "TEMP B-TREE") {
		t.Errorf("recent() unexpectedly used a temp B-tree:\n%s", recentPlan)
	}

	dashQuotesPlan := planText(
		`SELECT catalog_link_id, rep_member_id, currency, total_cents, status, created_at
		 FROM quote_requests
		 WHERE workspace_id = ? AND catalog_link_id IN (?, ?)
		   AND created_at >= ? AND created_at < ?`,
		s.workspace.ID, repLink.ID, otherLink.ID, start, end,
	)
	if !strings.Contains(dashQuotesPlan, "COVERING INDEX quote_requests_workspace_id_catalog_link_id_created_at_rep_member_id_currency_total_cents_status_index") ||
		!strings.Contains(dashQuotesPlan, "created_at>?") {
		t.Errorf("quoteDashboardRows() did not use the covering range index:\n%s", dashQuotesPlan)
	}

	tallyQuotesPlan := planText(
		`SELECT catalog_link_id, rep_member_id, created_at, items_json
		 FROM quote_requests
		 WHERE workspace_id = ? AND catalog_link_id IN (?, ?)
		   AND created_at >= ? AND created_at < ?`,
		s.workspace.ID, repLink.ID, otherLink.ID, start, end,
	)
	if !strings.Contains(tallyQuotesPlan, "quote_requests_workspace_id_catalog_link_id_created_at_rep_member_id_currency_total_cents_status_index") ||
		!strings.Contains(tallyQuotesPlan, "created_at>?") {
		t.Errorf("quoteTallies() did not seek on created_at via the range index:\n%s", tallyQuotesPlan)
	}
}

func TestDashboardWeeklyEventsBucketArgentinaMidnightBoundary(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "weekly-midnight-link" })

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, intent.Location())
	tomorrow := intent.DayStart(now).AddDate(0, 0, 1)
	weekAgo := tomorrow.AddDate(0, 0, -7)

	// 02:59:59 UTC belongs to the final day of week 5; 03:00:00 UTC starts week 6.
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "w5-open", weekAgo.Add(-time.Second))
	seedIntentEvent(t, s, link, &s.products[0], models.EventProductView, "w5-view", weekAgo.Add(-time.Second))
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "w6-open", weekAgo)
	seedIntentEvent(t, s, link, &s.products[0], models.EventProductView, "w6-view", weekAgo)

	metrics := intent.NewMetrics(s.workspace.ID, []int64{link.ID}, visibleQuotes(s.admin))
	dash, err := metrics.Dashboard(ctx, now, models.ARS, []models.CatalogLink{link})
	if err != nil {
		t.Fatal(err)
	}
	if len(dash.Activity) != 7 {
		t.Fatalf("activity weeks = %d, want 7", len(dash.Activity))
	}
	if dash.Activity[5].Opens != 1 || dash.Activity[5].Views != 1 {
		t.Errorf("activity[5] = %+v, want 1 open and 1 view", dash.Activity[5])
	}
	if dash.Activity[6].Opens != 1 || dash.Activity[6].Views != 1 {
		t.Errorf("activity[6] = %+v, want 1 open and 1 view", dash.Activity[6])
	}
}
