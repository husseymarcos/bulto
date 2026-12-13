package feature_test

import (
	"reflect"
	"testing"
	"time"

	"app/database/factories"
	"app/intent"
	"app/models"
)

// The analytics page reads counts and per-link opens from one grouped scan;
// the combined result must match the two separate reads it replaces.
func TestCountsAndOpensByLinkMatchesSeparateReads(t *testing.T) {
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

	metrics := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID, otherLink.ID}, visibleQuotes(s.admin))
	counts, opensByLink, err := metrics.CountsAndOpensByLink(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts, err := metrics.Counts(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	wantOpens, err := metrics.OpensByLink(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if counts != wantCounts {
		t.Fatalf("combined counts = %+v, separate counts = %+v", counts, wantCounts)
	}
	if !reflect.DeepEqual(opensByLink, wantOpens) {
		t.Fatalf("combined opens by link = %v, separate = %v", opensByLink, wantOpens)
	}
	if counts.Opens != 3 || counts.ProductViews != 1 || counts.Searches != 1 || counts.Sessions != 4 {
		t.Fatalf("counts = %+v, want 3 opens, 1 view, 1 search, 4 sessions", counts)
	}

	empty := intent.NewMetrics(s.workspace.ID, []int64{}, visibleQuotes(s.admin))
	zeroCounts, zeroOpens, err := empty.CountsAndOpensByLink(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if zeroCounts != (intent.Counts{}) || len(zeroOpens) != 0 {
		t.Fatalf("empty link set = %+v, %v, want zero counts and no opens", zeroCounts, zeroOpens)
	}
	zeroStats, err := empty.Quotes(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if zeroStats.Total != 0 || zeroStats.ByLink == nil || zeroStats.ByRep == nil || zeroStats.ByProduct == nil {
		t.Fatalf("empty link set quote stats = %+v, want zero total with initialized maps", zeroStats)
	}
}

// Quote tallies now run in SQL; they must keep the Go tally's rules: a
// product counts once per quote even when repeated in the snapshot, reps
// only tally their own quotes, and a quote with no item snapshot still
// counts toward the totals without inventing a product.
func TestQuotesTalliesRespectScopeDedupAndNullItems(t *testing.T) {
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

	admin := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID, otherLink.ID}, visibleQuotes(s.admin))
	stats, err := admin.Quotes(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 4 || stats.ByLink[repLink.ID] != 3 || stats.ByLink[otherLink.ID] != 1 ||
		stats.ByRep[s.rep.ID] != 2 || stats.ByRep[s.otherRep.ID] != 2 {
		t.Fatalf("admin quote stats = %+v, want total 4 split 3/1 by link and 2/2 by rep", stats)
	}
	wantProducts := map[int64]int64{
		s.products[0].ID: 1,
		s.products[1].ID: 2,
		s.products[2].ID: 2,
	}
	if !reflect.DeepEqual(stats.ByProduct, wantProducts) {
		t.Fatalf("admin quotes by product = %v, want %v", stats.ByProduct, wantProducts)
	}

	rep := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	repStats, err := rep.Quotes(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if repStats.Total != 2 || repStats.ByRep[s.rep.ID] != 2 || len(repStats.ByRep) != 1 {
		t.Fatalf("rep quote stats = %+v, want only the rep's 2 quotes on the rep link", repStats)
	}
	wantRepProducts := map[int64]int64{
		s.products[0].ID: 1,
		s.products[1].ID: 1,
	}
	if !reflect.DeepEqual(repStats.ByProduct, wantRepProducts) {
		t.Fatalf("rep quotes by product = %v, want %v", repStats.ByProduct, wantRepProducts)
	}
}

// The trend series buckets events and quotes by Argentina calendar day
// (a 23:30 ART view is already tomorrow in UTC), zero-fills quiet days,
// and stays inside the caller's link set.
func TestDailySeriesBucketsArgentinaDaysAndScopesLinks(t *testing.T) {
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
	series, err := admin.DailySeries(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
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

	counts, err := admin.Counts(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Opens != 2 || counts.ProductViews != 1 || counts.AddToCart != 1 || counts.Searches != 1 {
		t.Fatalf("counts = %+v, want 2 opens, 1 view, 1 cart add, 1 search", counts)
	}

	rep := intent.NewMetrics(s.workspace.ID, []int64{repLink.ID}, visibleQuotes(s.rep))
	repSeries, err := rep.DailySeries(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if repSeries[2].Opens != 0 || repSeries[2].Searches != 0 || repSeries[2].Quotes != 0 ||
		repSeries[2].AddToCart != 1 || repSeries[1].ProductViews != 1 {
		t.Fatalf("rep series = %+v, want only the rep link's own activity", repSeries)
	}

	empty := intent.NewMetrics(s.workspace.ID, []int64{}, visibleQuotes(s.admin))
	zeroSeries, err := empty.DailySeries(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if len(zeroSeries) != 3 || zeroSeries[1] != (intent.DailyPoint{Date: day2.Format(time.DateOnly)}) {
		t.Fatalf("empty link set series = %+v, want three zero-filled days", zeroSeries)
	}
}
