package analytics

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/intent"
	"app/models"
)

// zeroQuoteMinViews is the view count at which a product with no quotes in
// range becomes a pricing or stock signal worth surfacing to admins.
const zeroQuoteMinViews = 5

type filters struct {
	From   string `json:"from"`
	To     string `json:"to"`
	LinkID int64  `json:"link_id"`
}

func (f *filters) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.From, rule.Max(32)),
		rule.Field(&f.To, rule.Max(32)),
		rule.Field(&f.LinkID, rule.Min(0)),
	)
}

type linkStat struct {
	LinkID      int64   `json:"link_id"`
	Title       string  `json:"title"`
	ClientLabel *string `json:"client_label"`
	RepMemberID int64   `json:"rep_member_id"`
	RepName     string  `json:"rep_name"`
	Opens       int64   `json:"opens"`
	Quotes      int64   `json:"quotes"`
}

type repStat struct {
	MemberID int64  `json:"member_id"`
	Name     string `json:"name"`
	Opens    int64  `json:"opens"`
	Quotes   int64  `json:"quotes"`
}

type linkOption struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	ClientLabel *string `json:"client_label"`
}

type recentEvent struct {
	EventType   string    `json:"event_type"`
	OccurredAt  time.Time `json:"occurred_at"`
	LinkID      int64     `json:"link_id"`
	LinkTitle   string    `json:"link_title"`
	ClientLabel *string   `json:"client_label"`
	ProductID   *int64    `json:"product_id"`
	ProductSKU  *string   `json:"product_sku"`
	ProductName *string   `json:"product_name"`
}

// Index is the buyer-intent dashboard. Admins see workspace-wide product
// signals and per-rep/per-link activity; reps only ever see aggregates
// over their own links because every query is scoped to the visible link
// set before any number is computed.
func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	var f filters
	if err := r.QueryInto(&f); err != nil {
		return web.Fail(err)
	}
	rng, err := intent.ParseRange(f.From, f.To, time.Now())
	if err != nil {
		var rangeErr *intent.RangeError
		if errors.As(err, &rangeErr) {
			return web.Fail(httperr.Invalid(rangeErr.Field, rangeErr.Message))
		}
		return web.Fail(err)
	}
	links, err := access.Links().OrderBy("title").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	linkIDs, scopedLinks := scopeLinks(links, f.LinkID)

	metrics := intent.NewMetrics(workspace.ID, linkIDs, access.Quotes)

	// The reads below are independent aggregates over the same range, so
	// they run concurrently; errors still surface in the sequential
	// order below. ProductActivity needs Quotes' per-product tallies, so
	// it starts as soon as Quotes lands while the rest are still running.
	var wg sync.WaitGroup
	var members []models.WorkspaceMember
	var membersErr error
	var counts intent.Counts
	var opensByLink map[int64]int64
	var countsErr error
	var quoteStats intent.QuoteStats
	var quotesErr error
	var series []intent.DailyPoint
	var seriesErr error
	var recentRows []models.CatalogEvent
	var recentErr error
	var activity []intent.ProductActivity
	var activityErr error
	quotesDone := make(chan struct{})

	wg.Add(5)
	go func() {
		defer wg.Done()
		members, membersErr = admin.Scoped[models.WorkspaceMember](access).With("user").Get(r)
	}()
	go func() {
		defer wg.Done()
		counts, opensByLink, countsErr = metrics.CountsAndOpensByLink(r, rng)
	}()
	go func() {
		defer wg.Done()
		quoteStats, quotesErr = metrics.Quotes(r, rng)
		close(quotesDone)
	}()
	go func() {
		defer wg.Done()
		series, seriesErr = dailySeries(r, access, workspace.ID, linkIDs, rng)
	}()
	go func() {
		defer wg.Done()
		recentRows, recentErr = metrics.Recent(r, rng, 20)
	}()

	<-quotesDone
	if access.IsAdmin() && quotesErr == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			activity, activityErr = metrics.ProductActivity(r, rng, quoteStats.ByProduct)
		}()
	}
	wg.Wait()

	for _, err := range []error{membersErr, countsErr, quotesErr, seriesErr, recentErr} {
		if err != nil {
			return web.Fail(err)
		}
	}

	memberNames := map[int64]string{}
	for _, m := range members {
		name := ""
		if m.User != nil {
			name = m.User.Name
		}
		memberNames[m.ID] = name
	}

	byLink := make([]linkStat, 0, len(scopedLinks))
	opensByRep := map[int64]int64{}
	for _, link := range scopedLinks {
		opensByRep[link.CreatedByMemberID] += opensByLink[link.ID]
		if opensByLink[link.ID] == 0 && quoteStats.ByLink[link.ID] == 0 {
			continue
		}
		byLink = append(byLink, linkStat{
			LinkID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel,
			RepMemberID: link.CreatedByMemberID, RepName: memberNames[link.CreatedByMemberID],
			Opens: opensByLink[link.ID], Quotes: quoteStats.ByLink[link.ID],
		})
	}
	sort.Slice(byLink, func(i, j int) bool {
		if byLink[i].Opens != byLink[j].Opens {
			return byLink[i].Opens > byLink[j].Opens
		}
		if byLink[i].Quotes != byLink[j].Quotes {
			return byLink[i].Quotes > byLink[j].Quotes
		}
		if byLink[i].Title != byLink[j].Title {
			return byLink[i].Title < byLink[j].Title
		}
		return byLink[i].LinkID < byLink[j].LinkID
	})

	recent := make([]recentEvent, 0, len(recentRows))
	for _, row := range recentRows {
		item := recentEvent{
			EventType:  string(row.EventType),
			OccurredAt: row.OccurredAt,
			LinkID:     row.CatalogLinkID,
		}
		if row.CatalogLink != nil {
			item.LinkTitle = row.CatalogLink.Title
			item.ClientLabel = row.CatalogLink.ClientLabel
		}
		if row.Product != nil {
			item.ProductID = &row.Product.ID
			item.ProductSKU = &row.Product.SKU
			item.ProductName = &row.Product.Name
		}
		recent = append(recent, item)
	}

	options := make([]linkOption, 0, len(links))
	for _, link := range links {
		options = append(options, linkOption{ID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel})
	}

	props := inertia.Props{
		"workspace": workspace,
		"range":     rng,
		"link_id":   f.LinkID,
		"links":     options,
		"totals":    intent.TotalsFrom(counts, quoteStats.Total),
		"series":    series,
		"by_link":   byLink,
		"recent":    recent,
	}

	if access.IsAdmin() {
		if activityErr != nil {
			return web.Fail(activityErr)
		}
		top := []intent.ProductActivity{}
		zeroQuote := []intent.ProductActivity{}
		for _, row := range activity {
			if row.Views > 0 && len(top) < 10 {
				top = append(top, row)
			}
			if row.Views >= zeroQuoteMinViews && row.Quotes == 0 && len(zeroQuote) < 10 {
				zeroQuote = append(zeroQuote, row)
			}
		}
		props["top_products"] = top
		props["zero_quote_products"] = zeroQuote
		props["by_rep"] = repActivity(opensByRep, quoteStats.ByRep, memberNames)
	}
	return inertia.Render("Admin/Analytics", props)
}

// scopeLinks narrows the visible links to the requested one. A link_id the
// member cannot see yields an empty scope rather than an error, so reps
// cannot probe other reps' links through the filter.
func scopeLinks(links []models.CatalogLink, linkID int64) ([]int64, []models.CatalogLink) {
	if linkID == 0 {
		ids := make([]int64, 0, len(links))
		for _, link := range links {
			ids = append(ids, link.ID)
		}
		return ids, links
	}
	for _, link := range links {
		if link.ID == linkID {
			return []int64{link.ID}, []models.CatalogLink{link}
		}
	}
	return []int64{}, []models.CatalogLink{}
}

func repActivity(opensByRep, quotesByRep map[int64]int64, memberNames map[int64]string) []repStat {
	ids := map[int64]bool{}
	for id := range opensByRep {
		ids[id] = true
	}
	for id := range quotesByRep {
		ids[id] = true
	}
	stats := []repStat{}
	for id := range ids {
		if opensByRep[id] == 0 && quotesByRep[id] == 0 {
			continue
		}
		stats = append(stats, repStat{
			MemberID: id, Name: memberNames[id],
			Opens: opensByRep[id], Quotes: quotesByRep[id],
		})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Opens != stats[j].Opens {
			return stats[i].Opens > stats[j].Opens
		}
		if stats[i].Name != stats[j].Name {
			return stats[i].Name < stats[j].Name
		}
		return stats[i].MemberID < stats[j].MemberID
	})
	return stats
}

// dailySeries is the chart's zero-filled per-day series for rng. It
// groups in SQL by UTC day and hour — timestamps are stored as UTC
// text, so substr reads them directly — and merges hours before 03:00
// UTC into the previous local day (Location is UTC-3 year-round) in
// Go, once per distinct day. Grouping quotes by SQL day instead of
// bucketing each row through intent.DayStart, whose Location() reload
// per row dominated this page, keeps the same scope (the visible-to
// quote builder) and the same buckets.
func dailySeries(ctx context.Context, access admin.Access, workspaceID int64, linkIDs []int64, rng intent.Range) ([]intent.DailyPoint, error) {
	loc := intent.Location()
	fromDay := intent.DayStart(rng.Start)
	if parsed, err := time.ParseInLocation(time.DateOnly, rng.From, loc); err == nil {
		fromDay = parsed
	}
	toDay := intent.DayStart(rng.End).AddDate(0, 0, -1)

	out := []intent.DailyPoint{}
	index := map[string]int{}
	for day := fromDay; !day.After(toDay); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		index[key] = len(out)
		out = append(out, intent.DailyPoint{Date: key})
	}

	prevDay := map[string]string{}
	localDay := func(utcDay, utcHour string) string {
		if utcHour >= "03" {
			return utcDay
		}
		if day, ok := prevDay[utcDay]; ok {
			return day
		}
		day := utcDay
		if parsed, err := time.ParseInLocation(time.DateOnly, utcDay, loc); err == nil {
			day = parsed.AddDate(0, 0, -1).Format(time.DateOnly)
		}
		prevDay[utcDay] = day
		return day
	}

	type dayCount struct {
		EventType string
		Day       string
		Hour      string
		Total     int64
	}
	eventRows, err := db.Table("catalog_events").
		Select("event_type").
		SelectRaw("substr(occurred_at, 1, 10) as day").
		SelectRaw("substr(occurred_at, 12, 2) as hour").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", workspaceID).
		WhereIn("catalog_link_id", linkIDs).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
			string(models.EventAddToCart), string(models.EventSearch),
		}).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type", "day", "hour").
		Get[dayCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range eventRows {
		i, ok := index[localDay(row.Day, row.Hour)]
		if !ok {
			continue
		}
		switch models.EventType(row.EventType) {
		case models.EventLinkOpen:
			out[i].Opens += row.Total
		case models.EventProductView:
			out[i].ProductViews += row.Total
		case models.EventAddToCart:
			out[i].AddToCart += row.Total
		case models.EventSearch:
			out[i].Searches += row.Total
		}
	}

	// Select converts the visible-to builder to a raw query keeping its
	// scope; the projection is unused because grouping is by day/hour.
	type quoteDayCount struct {
		Day   string
		Hour  string
		Total int64
	}
	quoteRows, err := access.Quotes().
		WhereIn("catalog_link_id", linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Select("catalog_link_id").
		SelectRaw("substr(created_at, 1, 10) as day").
		SelectRaw("substr(created_at, 12, 2) as hour").
		SelectRaw("count(*) as total").
		GroupBy("day", "hour").
		Get[quoteDayCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range quoteRows {
		if i, ok := index[localDay(row.Day, row.Hour)]; ok {
			out[i].Quotes += row.Total
		}
	}
	return out, nil
}
