package feature_test

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/intent"
	"app/models"
)

// oracle recomputes what intent.Metrics reports straight from the stored
// events and quotes, one row at a time and without the daily rollup
// tables. It is the slow, obvious reading the triggers must agree with.
type oracle struct {
	member   models.WorkspaceMember
	links    []models.CatalogLink
	events   []models.CatalogEvent
	quotes   []models.QuoteRequest
	products map[int64]models.Product
	names    map[int64]string
}

func newOracle(tb testing.TB, ctx context.Context, member models.WorkspaceMember, links []models.CatalogLink) oracle {
	tb.Helper()
	o := oracle{member: member, links: links, products: map[int64]models.Product{}, names: map[int64]string{}}
	visible := map[int64]bool{}
	for _, link := range links {
		visible[link.ID] = true
	}
	events, err := model.Query[models.CatalogEvent]().WhereEq("workspace_id", member.WorkspaceID).
		With("catalog_link", "product").Get(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	for _, event := range events {
		if visible[event.CatalogLinkID] {
			o.events = append(o.events, event)
		}
	}
	quotes, err := model.Query[models.QuoteRequest]().WhereEq("workspace_id", member.WorkspaceID).Get(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	for _, quote := range quotes {
		if visible[quote.CatalogLinkID] && (member.IsAdmin() || quote.RepMemberID == member.ID) {
			o.quotes = append(o.quotes, quote)
		}
	}
	products, err := model.Query[models.Product]().WhereEq("workspace_id", member.WorkspaceID).Get(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	for _, product := range products {
		o.products[product.ID] = product
	}
	members, err := model.Query[models.WorkspaceMember]().WhereEq("workspace_id", member.WorkspaceID).With("user").Get(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	for _, m := range members {
		o.names[m.ID] = m.User.Name
	}
	return o
}

func within(at, start, end time.Time) bool { return !at.Before(start) && at.Before(end) }

func localDate(at time.Time) string { return at.In(intent.Location()).Format(time.DateOnly) }

func (o oracle) sessions(start, end time.Time) int64 {
	seen := map[string]bool{}
	for _, event := range o.events {
		if within(event.OccurredAt, start, end) {
			seen[event.SessionHash] = true
		}
	}
	return int64(len(seen))
}

func (o oracle) analytics(rng intent.Range) intent.AnalyticsReport {
	report := intent.AnalyticsReport{
		Series: []intent.DailyPoint{}, ByLink: []intent.LinkStat{}, Recent: []intent.RecentEvent{},
	}
	day := map[string]int{}
	for at := rng.Start; at.Before(rng.End); at = at.AddDate(0, 0, 1) {
		day[localDate(at)] = len(report.Series)
		report.Series = append(report.Series, intent.DailyPoint{Date: localDate(at)})
	}
	opens, quoted := map[int64]int64{}, map[int64]int64{}
	repOpens, repQuoted := map[int64]int64{}, map[int64]int64{}
	views, productQuotes := map[int64]int64{}, map[int64]int64{}
	creator := map[int64]int64{}
	for _, link := range o.links {
		creator[link.ID] = link.CreatedByMemberID
	}

	var feed []models.CatalogEvent
	for _, event := range o.events {
		if !within(event.OccurredAt, rng.Start, rng.End) {
			continue
		}
		point := &report.Series[day[localDate(event.OccurredAt)]]
		switch event.EventType {
		case models.EventLinkOpen:
			report.Totals.Opens++
			point.Opens++
			opens[event.CatalogLinkID]++
			repOpens[creator[event.CatalogLinkID]]++
			feed = append(feed, event)
		case models.EventProductView:
			report.Totals.ProductViews++
			point.ProductViews++
			if event.ProductID != nil {
				views[*event.ProductID]++
			}
			feed = append(feed, event)
		case models.EventAddToCart:
			report.Totals.AddToCart++
			point.AddToCart++
		case models.EventSearch:
			report.Totals.Searches++
			point.Searches++
		}
	}
	report.Totals.Sessions = o.sessions(rng.Start, rng.End)
	for _, quote := range o.quotes {
		if !within(quote.CreatedAt, rng.Start, rng.End) {
			continue
		}
		report.Totals.Quotes++
		report.Series[day[localDate(quote.CreatedAt)]].Quotes++
		quoted[quote.CatalogLinkID]++
		repQuoted[quote.RepMemberID]++
		inQuote := map[int64]bool{}
		for _, item := range quote.Items.V {
			inQuote[item.ProductID] = true
		}
		for id := range inQuote {
			productQuotes[id]++
		}
	}

	for _, link := range o.links {
		if opens[link.ID]+quoted[link.ID] > 0 {
			report.ByLink = append(report.ByLink, intent.LinkStat{
				LinkID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel,
				RepMemberID: link.CreatedByMemberID, RepName: o.names[link.CreatedByMemberID],
				Opens: opens[link.ID], Quotes: quoted[link.ID],
			})
		}
	}
	slices.SortFunc(report.ByLink, func(a, b intent.LinkStat) int {
		return cmp.Or(cmp.Compare(b.Opens, a.Opens), cmp.Compare(b.Quotes, a.Quotes),
			cmp.Compare(a.Title, b.Title), cmp.Compare(a.LinkID, b.LinkID))
	})

	slices.SortFunc(feed, func(a, b models.CatalogEvent) int {
		return cmp.Or(b.OccurredAt.Compare(a.OccurredAt), cmp.Compare(b.ID, a.ID))
	})
	for _, event := range feed[:min(len(feed), 20)] {
		row := intent.RecentEvent{
			EventType: string(event.EventType), OccurredAt: event.OccurredAt, LinkID: event.CatalogLinkID,
			LinkTitle: event.CatalogLink.Title, ClientLabel: event.CatalogLink.ClientLabel,
		}
		if event.Product != nil {
			row.ProductID, row.ProductSKU, row.ProductName = &event.Product.ID, &event.Product.SKU, &event.Product.Name
		}
		report.Recent = append(report.Recent, row)
	}
	if !o.member.IsAdmin() {
		return report
	}

	report.ByRep = []intent.RepStat{}
	for id, name := range o.names {
		if repOpens[id]+repQuoted[id] > 0 {
			report.ByRep = append(report.ByRep, intent.RepStat{
				MemberID: id, Name: name, Opens: repOpens[id], Quotes: repQuoted[id],
			})
		}
	}
	slices.SortFunc(report.ByRep, func(a, b intent.RepStat) int {
		return cmp.Or(cmp.Compare(b.Opens, a.Opens), cmp.Compare(a.Name, b.Name), cmp.Compare(a.MemberID, b.MemberID))
	})

	report.TopProducts, report.ZeroQuoteProducts = []intent.ProductActivity{}, []intent.ProductActivity{}
	viewed := slices.SortedFunc(maps.Keys(views), func(a, b int64) int {
		return cmp.Or(cmp.Compare(views[b], views[a]),
			cmp.Compare(o.products[a].SKU, o.products[b].SKU), cmp.Compare(a, b))
	})
	for _, id := range viewed {
		product := o.products[id]
		row := intent.ProductActivity{
			ProductID: id, SKU: product.SKU, Name: product.Name,
			StockStatus: string(product.StockStatus), Views: views[id], Quotes: productQuotes[id],
		}
		if len(report.TopProducts) < 10 {
			report.TopProducts = append(report.TopProducts, row)
		}
		if row.Views >= 5 && row.Quotes == 0 && len(report.ZeroQuoteProducts) < 10 {
			report.ZeroQuoteProducts = append(report.ZeroQuoteProducts, row)
		}
	}
	return report
}

func (o oracle) dashboard(now time.Time, currency models.Currency) intent.Dashboard {
	end := intent.DayStart(now).AddDate(0, 0, 1)
	ago := func(days int) time.Time { return end.AddDate(0, 0, -days) }

	// quotes counts the quotes placed in a window, and values the priced
	// ones in the workspace currency.
	quotes := func(start, end time.Time) (count, priced, cents int64) {
		for _, quote := range o.quotes {
			if !within(quote.CreatedAt, start, end) {
				continue
			}
			count++
			if quote.Currency == currency && quote.TotalCents > 0 {
				priced++
				cents += quote.TotalCents
			}
		}
		return count, priced, cents
	}
	ratio := func(a, b int64) int64 {
		if b == 0 {
			return 0
		}
		return a / b
	}

	dash := intent.Dashboard{Activity: []intent.DashboardWeek{}}
	count, priced, cents := quotes(ago(7), end)
	countBefore, pricedBefore, centsBefore := quotes(ago(14), ago(7))
	dash.KPIs.Quotes = intent.KPI{Current: count, Previous: countBefore}
	dash.KPIs.Average = intent.KPI{Current: ratio(cents, priced), Previous: ratio(centsBefore, pricedBefore)}
	dash.KPIs.Conversion = intent.KPI{
		Current:  ratio(count*100, o.sessions(ago(7), end)),
		Previous: ratio(countBefore*100, o.sessions(ago(14), ago(7))),
	}

	dash.Revenue.Currency = currency
	_, _, dash.Revenue.TotalCents = quotes(ago(30), end)
	_, _, dash.Revenue.PreviousCents = quotes(ago(60), ago(30))
	for i := 30; i > 0; i-- {
		_, _, cents := quotes(ago(i), ago(i-1))
		dash.Revenue.Points = append(dash.Revenue.Points, intent.RevenuePoint{Date: localDate(ago(i)), TotalCents: cents})
	}
	for i := 7; i > 0; i-- {
		start, stop := ago(7*i), ago(7*(i-1))
		week := intent.DashboardWeek{Start: localDate(start)}
		week.Quotes, _, _ = quotes(start, stop)
		for _, event := range o.events {
			if !within(event.OccurredAt, start, stop) {
				continue
			}
			switch event.EventType {
			case models.EventLinkOpen:
				week.Opens++
			case models.EventProductView:
				week.Views++
			}
		}
		dash.Activity = append(dash.Activity, week)
	}

	statuses, reps, links := map[models.QuoteStatus]int64{}, map[int64]int64{}, map[int64]int64{}
	for _, quote := range o.quotes {
		if within(quote.CreatedAt, ago(30), end) {
			statuses[quote.Status]++
			reps[quote.RepMemberID]++
			links[quote.CatalogLinkID]++
		}
	}
	for _, status := range []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed} {
		dash.Statuses = append(dash.Statuses, intent.Share{Label: string(status), Quotes: statuses[status]})
	}
	repNames, linkNames := map[int64]string{}, map[int64]string{}
	for _, link := range o.links {
		linkNames[link.ID] = link.Title
		if link.ClientLabel != nil && *link.ClientLabel != "" {
			linkNames[link.ID] = *link.ClientLabel
		}
		if link.CreatedByMember != nil {
			repNames[link.CreatedByMemberID] = o.names[link.CreatedByMemberID]
		}
	}
	dash.ByRep, dash.ByLink = topFour(reps, repNames), topFour(links, linkNames)
	return dash
}

func topFour(quotes map[int64]int64, names map[int64]string) []intent.Share {
	out := []intent.Share{}
	for id, n := range quotes {
		out = append(out, intent.Share{Label: cmp.Or(names[id], "Sin nombre"), Quotes: n})
	}
	slices.SortFunc(out, func(a, b intent.Share) int {
		return cmp.Or(cmp.Compare(b.Quotes, a.Quotes), cmp.Compare(a.Label, b.Label))
	})
	if len(out) <= 4 {
		return out
	}
	rest := intent.Share{Label: "Otros"}
	for _, share := range out[3:] {
		rest.Quotes += share.Quotes
	}
	return append(out[:3:3], rest)
}

// assertMatchesOracle checks both reports of one member over links against
// the oracle.
func assertMatchesOracle(tb testing.TB, ctx context.Context, label string, member models.WorkspaceMember, links []models.CatalogLink, rng intent.Range, now time.Time) {
	tb.Helper()
	metrics, want := intent.NewMetrics(member, links), newOracle(tb, ctx, member, links)
	report, err := metrics.Analytics(ctx, rng)
	if err != nil {
		tb.Fatalf("%s analytics: %v", label, err)
	}
	assertJSONEqual(tb, label+" analytics", report, want.analytics(rng))
	dash, err := metrics.Dashboard(ctx, now, models.ARS)
	if err != nil {
		tb.Fatalf("%s dashboard: %v", label, err)
	}
	assertJSONEqual(tb, label+" dashboard", dash, want.dashboard(now, models.ARS))
}

func assertJSONEqual(tb testing.TB, label string, got, want any) {
	tb.Helper()
	gotRaw, err := json.Marshal(got)
	if err != nil {
		tb.Fatalf("%s marshal got: %v", label, err)
	}
	wantRaw, err := json.Marshal(want)
	if err != nil {
		tb.Fatalf("%s marshal want: %v", label, err)
	}
	if string(gotRaw) != string(wantRaw) {
		tb.Fatalf("%s mismatch:\n got: %s\nwant: %s", label, gotRaw, wantRaw)
	}
}
