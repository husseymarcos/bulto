package intent

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const maxRangeDays = 366

// localDayExpr buckets a stored UTC timestamp by its calendar day in
// Location. The zone is UTC-3 year-round, so the fixed SQL shift is
// exact for every date the dashboards can show.
const localDayExpr = "date(occurred_at, '-3 hours') as day"

// rangeTimeZone is the calendar timezone for dashboard date ranges. The
// page presets and timestamps use the same zone, so a day on screen is
// the day the server filters. Stored timestamps remain UTC.
const rangeTimeZone = "America/Argentina/Buenos_Aires"

// cachedLocation loads the zone once: LoadLocation re-reads tzdata on
// every call, and DayStart (called once per quote row in DailySeries)
// paid that twice per row.
var cachedLocation = sync.OnceValue(func() *time.Location {
	if loc, err := time.LoadLocation(rangeTimeZone); err == nil {
		return loc
	}
	// Argentina has kept UTC-3 year-round since 2009, and ranges span at
	// most 366 days, so the fixed offset is exact where it matters when
	// the host has no zoneinfo database.
	return time.FixedZone(rangeTimeZone, -3*60*60)
})

// Location is the calendar timezone dashboards bucket days in.
func Location() *time.Location { return cachedLocation() }

// DayStart is the start of the calendar day containing t in Location.
func DayStart(t time.Time) time.Time {
	loc := Location()
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

// Range is a calendar date range: From and To are the YYYY-MM-DD days
// shown to the user, Start and End the matching instants as [Start, End).
type Range struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Start time.Time `json:"-"`
	End   time.Time `json:"-"` // exclusive
}

// RangeError is a rejected date range: the form field it belongs to
// and the message shown for it. Handlers map it to their HTTP
// validation error shape.
type RangeError struct {
	Field   string
	Message string
}

func (e *RangeError) Error() string { return e.Message }

// ParseRange resolves from and to query dates against now. Either date
// may be blank: to defaults to today and from to 29 days before it.
func ParseRange(from, to string, now time.Time) (Range, error) {
	loc := Location()
	toDay := DayStart(now)
	if strings.TrimSpace(to) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(to), loc)
		if err != nil {
			return Range{}, &RangeError{Field: "to", Message: "Usá el formato AAAA-MM-DD."}
		}
		toDay = parsed
	}
	fromDay := toDay.AddDate(0, 0, -29)
	if strings.TrimSpace(from) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(from), loc)
		if err != nil {
			return Range{}, &RangeError{Field: "from", Message: "Usá el formato AAAA-MM-DD."}
		}
		fromDay = parsed
	}
	if fromDay.After(toDay) {
		return Range{}, &RangeError{Field: "from", Message: "La fecha inicial debe ser igual o anterior a la final."}
	}
	if toDay.Sub(fromDay) > maxRangeDays*24*time.Hour {
		return Range{}, &RangeError{Field: "from", Message: "El rango máximo es de 366 días."}
	}
	return Range{
		From: fromDay.Format("2006-01-02"), To: toDay.Format("2006-01-02"),
		Start: fromDay, End: toDay.AddDate(0, 0, 1),
	}, nil
}

// Metrics reads buyer-intent aggregates over one link set in one
// workspace. Event reads are scoped to the link set; quote reads run
// on the caller's visible-to quote query (see handlers/admin Access),
// narrowed to the same link set.
type Metrics struct {
	workspaceID int64
	linkIDs     []int64
	quotes      func() *model.Builder[models.QuoteRequest]
}

func NewMetrics(workspaceID int64, linkIDs []int64, quotes func() *model.Builder[models.QuoteRequest]) Metrics {
	return Metrics{workspaceID: workspaceID, linkIDs: linkIDs, quotes: quotes}
}

func (m Metrics) events(rng Range) *model.Builder[models.CatalogEvent] {
	return model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End)
}

// Counts are the event totals in a range. Sessions counts distinct
// buyer session hashes across every event type.
type Counts struct {
	Opens        int64 `json:"opens"`
	ProductViews int64 `json:"product_views"`
	AddToCart    int64 `json:"add_to_cart"`
	Searches     int64 `json:"searches"`
	Sessions     int64 `json:"sessions"`
}

// Totals are the page headline numbers in a range: the event counts
// plus the quotes placed in it.
type Totals struct {
	Opens        int64 `json:"opens"`
	ProductViews int64 `json:"product_views"`
	AddToCart    int64 `json:"add_to_cart"`
	Searches     int64 `json:"searches"`
	Quotes       int64 `json:"quotes"`
	Sessions     int64 `json:"sessions"`
}

// TotalsFrom combines event counts with the quote total for a range.
func TotalsFrom(counts Counts, quotes int64) Totals {
	return Totals{
		Opens: counts.Opens, ProductViews: counts.ProductViews, AddToCart: counts.AddToCart,
		Searches: counts.Searches, Quotes: quotes, Sessions: counts.Sessions,
	}
}

type eventTypeLinkCount struct {
	EventType     string
	CatalogLinkID int64
	Total         int64
}

// eventTypeLinkCounts counts open, view, cart-add, and search events per
// type and link in one grouped scan, so a page that needs both the totals
// and the per-link opens does not scan the event range twice.
func (m Metrics) eventTypeLinkCounts(ctx context.Context, rng Range) ([]eventTypeLinkCount, error) {
	return db.Table("catalog_events").
		Select("event_type").
		Select("catalog_link_id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
			string(models.EventAddToCart), string(models.EventSearch),
		}).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type", "catalog_link_id").
		Get[eventTypeLinkCount](ctx)
}

func (m Metrics) Counts(ctx context.Context, rng Range) (Counts, error) {
	rows, err := m.eventTypeLinkCounts(ctx, rng)
	if err != nil {
		return Counts{}, err
	}
	var counts Counts
	for _, row := range rows {
		switch models.EventType(row.EventType) {
		case models.EventLinkOpen:
			counts.Opens += row.Total
		case models.EventProductView:
			counts.ProductViews += row.Total
		case models.EventAddToCart:
			counts.AddToCart += row.Total
		case models.EventSearch:
			counts.Searches += row.Total
		}
	}
	counts.Sessions, err = m.Sessions(ctx, rng)
	if err != nil {
		return Counts{}, err
	}
	return counts, nil
}

// CountsAndOpensByLink answers Counts and OpensByLink from a single
// grouped event scan (plus the distinct-sessions scan Counts needs), for
// pages that render both.
func (m Metrics) CountsAndOpensByLink(ctx context.Context, rng Range) (Counts, map[int64]int64, error) {
	rows, err := m.eventTypeLinkCounts(ctx, rng)
	if err != nil {
		return Counts{}, nil, err
	}
	var counts Counts
	opensByLink := map[int64]int64{}
	for _, row := range rows {
		switch models.EventType(row.EventType) {
		case models.EventLinkOpen:
			counts.Opens += row.Total
			opensByLink[row.CatalogLinkID] += row.Total
		case models.EventProductView:
			counts.ProductViews += row.Total
		case models.EventAddToCart:
			counts.AddToCart += row.Total
		case models.EventSearch:
			counts.Searches += row.Total
		}
	}
	counts.Sessions, err = m.Sessions(ctx, rng)
	if err != nil {
		return Counts{}, nil, err
	}
	return counts, opensByLink, nil
}

// Sessions counts distinct buyer session hashes in a range.
func (m Metrics) Sessions(ctx context.Context, rng Range) (int64, error) {
	n, err := m.events(rng).CountDistinct(ctx, "session_hash")
	return int64(n), err
}

// OpensByLink counts link_open events per link in a range.
func (m Metrics) OpensByLink(ctx context.Context, rng Range) (map[int64]int64, error) {
	rows, err := m.eventTypeLinkCounts(ctx, rng)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		if models.EventType(row.EventType) == models.EventLinkOpen {
			out[row.CatalogLinkID] += row.Total
		}
	}
	return out, nil
}

// ProductViews counts product_view events per product in a range.
func (m Metrics) ProductViews(ctx context.Context, rng Range) (map[int64]int64, error) {
	type viewCount struct {
		ProductID int64
		Total     int64
	}
	rows, err := db.Table("catalog_events").
		Select("product_id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereEq("event_type", string(models.EventProductView)).
		WhereNotNull("product_id").
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("product_id").
		Get[viewCount](ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		out[row.ProductID] = row.Total
	}
	return out, nil
}

// ProductActivity joins per-product views with per-product quotes
// (counted once per quote, see Quotes) and catalog rows, most viewed
// first.
type ProductActivity struct {
	ProductID   int64  `json:"product_id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	StockStatus string `json:"stock_status"`
	Views       int64  `json:"views"`
	Quotes      int64  `json:"quotes"`
}

func (m Metrics) ProductActivity(ctx context.Context, rng Range, productQuotes map[int64]int64) ([]ProductActivity, error) {
	views, err := m.ProductViews(ctx, rng)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(views)+len(productQuotes))
	seen := map[int64]bool{}
	for id := range views {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range productQuotes {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []ProductActivity{}, nil
	}
	// Only the columns the activity list renders, so wide product rows
	// (descriptions) never cross the wire just to be summarized.
	type productLite struct {
		ID          int64
		SKU         string
		Name        string
		StockStatus string
	}
	products, err := model.Query[models.Product]().
		WhereEq("workspace_id", m.workspaceID).WhereIn("id", ids).
		Select("id", "sku", "name", "stock_status").
		Get[productLite](ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]productLite{}
	for _, product := range products {
		byID[product.ID] = product
	}
	stats := make([]ProductActivity, 0, len(ids))
	for _, id := range ids {
		product, found := byID[id]
		if !found {
			continue
		}
		stats = append(stats, ProductActivity{
			ProductID: id, SKU: product.SKU, Name: product.Name,
			StockStatus: product.StockStatus, Views: views[id], Quotes: productQuotes[id],
		})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Views != stats[j].Views {
			return stats[i].Views > stats[j].Views
		}
		if stats[i].SKU != stats[j].SKU {
			return stats[i].SKU < stats[j].SKU
		}
		return stats[i].ProductID < stats[j].ProductID
	})
	return stats, nil
}

// QuoteRows loads the visible quotes on this link set in a range.
func (m Metrics) QuoteRows(ctx context.Context, rng Range) ([]models.QuoteRequest, error) {
	return m.quotes().
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Get(ctx)
}

// QuoteDashboardRows loads only the quote columns the dashboard buckets
// on. The full rows carry the items JSON snapshot and buyer fields the
// dashboard never reads, so projecting them out keeps a wide window of
// quotes cheap to scan.
func (m Metrics) QuoteDashboardRows(ctx context.Context, rng Range) ([]models.QuoteRequest, error) {
	return m.quotes().
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Select("catalog_link_id", "rep_member_id", "currency", "total_cents", "status", "created_at").
		Get[models.QuoteRequest](ctx)
}

// QuoteStats aggregates the quotes in a range. ByProduct counts each
// quote once per product from its item snapshot, so orders placed
// before event tracking shipped cannot invent zero-quote signals the
// way quote_submit events alone would.
type QuoteStats struct {
	Total     int64
	ByLink    map[int64]int64
	ByRep     map[int64]int64
	ByProduct map[int64]int64
}

func (m Metrics) Quotes(ctx context.Context, rng Range) (QuoteStats, error) {
	stats := QuoteStats{
		ByLink:    map[int64]int64{},
		ByRep:     map[int64]int64{},
		ByProduct: map[int64]int64{},
	}
	// Read only the columns the tallies need: full quote rows also carry
	// buyer fields and timestamps the counts never look at. The scan
	// still starts from the caller's visible-quote builder, so the
	// workspace and admin/rep scope applies unchanged. Item snapshots
	// decode into a product-only shape, since the other snapshot fields
	// (names, prices) are irrelevant to counting.
	type quoteRow struct {
		CatalogLinkID int64
		RepMemberID   int64
		ItemsJSON     string `db:"items_json"`
	}
	type quoteItemRef struct {
		ProductID int64 `json:"product_id"`
	}
	rows, err := m.quotes().
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Select("catalog_link_id", "rep_member_id", "items_json").
		Get[quoteRow](ctx)
	if err != nil {
		return QuoteStats{}, err
	}
	seen := map[int64]bool{}
	var items []quoteItemRef
	for _, row := range rows {
		stats.Total++
		stats.ByLink[row.CatalogLinkID]++
		stats.ByRep[row.RepMemberID]++
		if err := json.Unmarshal([]byte(row.ItemsJSON), &items); err != nil {
			return QuoteStats{}, err
		}
		clear(seen)
		for _, item := range items {
			if !seen[item.ProductID] {
				seen[item.ProductID] = true
				stats.ByProduct[item.ProductID]++
			}
		}
	}
	return stats, nil
}

// Recent returns the latest opens and product views in a range, newest
// first. quote_submit rows are excluded: one row per quoted product
// would let a single order crowd every follow-up signal out of the feed.
func (m Metrics) Recent(ctx context.Context, rng Range, limit int) ([]models.CatalogEvent, error) {
	return m.events(rng).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		With("catalog_link", "product").
		OrderByDesc("occurred_at").OrderByDesc("id").
		Limit(limit).Get(ctx)
}

// WeekActivity is one calendar week's opens and product views.
type WeekActivity struct {
	Start time.Time
	Opens int64
	Views int64
}

// WeeklyEvents counts opens and views per week for weeks weeks starting
// at from, in a single grouped query instead of one count per week and
// type. Days are calendar days in Location: occurred_at is stored in
// UTC and the zone is UTC-3 year-round, so the SQL day shift below is
// exact for every date the dashboards can show.
func (m Metrics) WeeklyEvents(ctx context.Context, from time.Time, weeks int) ([]WeekActivity, error) {
	out := make([]WeekActivity, weeks)
	for i := range out {
		out[i].Start = from.AddDate(0, 0, 7*i)
	}
	type dayCount struct {
		EventType string
		Day       string
		Total     int64
	}
	rows, err := db.Table("catalog_events").
		Select("event_type").
		SelectRaw(localDayExpr).
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		WhereGe("occurred_at", from).
		WhereLt("occurred_at", from.AddDate(0, 0, 7*weeks)).
		GroupBy("event_type", "day").
		Get[dayCount](ctx)
	if err != nil {
		return nil, err
	}
	startDay := DayStart(from)
	for _, row := range rows {
		day, err := time.ParseInLocation(time.DateOnly, row.Day, Location())
		if err != nil {
			continue
		}
		index := int(day.Sub(startDay).Hours()/24) / 7
		if index < 0 || index >= weeks {
			continue
		}
		switch models.EventType(row.EventType) {
		case models.EventLinkOpen:
			out[index].Opens += row.Total
		case models.EventProductView:
			out[index].Views += row.Total
		}
	}
	return out, nil
}

// DailyPoint is one calendar day of buyer activity in a range: beacon
// events by type plus the quotes placed that day.
type DailyPoint struct {
	Date         string `json:"date"`
	Opens        int64  `json:"opens"`
	ProductViews int64  `json:"product_views"`
	AddToCart    int64  `json:"add_to_cart"`
	Searches     int64  `json:"searches"`
	Quotes       int64  `json:"quotes"`
}

// DailySeries counts opens, product views, cart adds, and searches per
// calendar day of rng in Location, plus quotes per created_at day, with
// zero-filled days so trend charts never interpolate missing dates. The
// event scan mirrors WeeklyEvents: occurred_at is stored in UTC and the
// zone is UTC-3 year-round, so the SQL day shift below is exact.
func (m Metrics) DailySeries(ctx context.Context, rng Range) ([]DailyPoint, error) {
	fromDay := DayStart(rng.Start)
	if parsed, err := time.ParseInLocation(time.DateOnly, rng.From, Location()); err == nil {
		fromDay = parsed
	}
	toDay := DayStart(rng.End).AddDate(0, 0, -1)

	out := []DailyPoint{}
	index := map[string]int{}
	for day := fromDay; !day.After(toDay); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		index[key] = len(out)
		out = append(out, DailyPoint{Date: key})
	}

	type dayCount struct {
		EventType string
		Day       string
		Total     int64
	}
	eventRows, err := db.Table("catalog_events").
		Select("event_type").
		SelectRaw(localDayExpr).
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
			string(models.EventAddToCart), string(models.EventSearch),
		}).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type", "day").
		Get[dayCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range eventRows {
		i, ok := index[row.Day]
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

	// Quotes count by order day on the caller's visible-to builder, the
	// same snapshot-based tally Quotes uses, so the series total always
	// matches the page totals.
	quoteRows, err := m.quotes().
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Select("created_at").
		Get[models.QuoteRequest](ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range quoteRows {
		if i, ok := index[DayStart(row.CreatedAt).Format(time.DateOnly)]; ok {
			out[i].Quotes++
		}
	}
	return out, nil
}

const (
	dashboardSeriesDays    = 30
	dashboardActivityWeeks = 7
	dashboardBreakdownSize = 4
)

// KPI is one headline number against the matching previous window.
type KPI struct {
	Current  int64 `json:"current"`
	Previous int64 `json:"previous"`
}

// DashboardKPIs are the week-against-week headline numbers: order
// counts, quote conversion over sessions, and average order value in
// the workspace currency.
type DashboardKPIs struct {
	Quotes     KPI `json:"quotes"`
	Conversion KPI `json:"conversion"`
	Average    KPI `json:"average"`
}

// RevenuePoint is one day of quoted value in the workspace currency.
type RevenuePoint struct {
	Date       string `json:"date"`
	TotalCents int64  `json:"total_cents"`
}

// DashboardRevenue is quoted value over the last 30 days against the
// 30 days before them, in one currency.
type DashboardRevenue struct {
	Currency      models.Currency `json:"currency"`
	TotalCents    int64           `json:"total_cents"`
	PreviousCents int64           `json:"previous_cents"`
	Points        []RevenuePoint  `json:"points"`
}

// Share is one labeled slice of a breakdown: quotes by status, rep,
// or link.
type Share struct {
	Label  string `json:"label"`
	Quotes int64  `json:"quotes"`
}

// DashboardWeek is one calendar week of opens, product views, and
// quotes on the home dashboard activity chart.
type DashboardWeek struct {
	Start  string `json:"start"`
	Opens  int64  `json:"opens"`
	Views  int64  `json:"views"`
	Quotes int64  `json:"quotes"`
}

// Dashboard is the workspace home rollup: last week against the one
// before, quoted value over the last 30 days, quote status totals,
// and the top reps and links.
type Dashboard struct {
	KPIs     DashboardKPIs
	Revenue  DashboardRevenue
	Statuses []Share
	ByRep    []Share
	ByLink   []Share
	Activity []DashboardWeek
}

type dashboardWindows struct {
	tomorrow            time.Time
	weekAgo             time.Time
	twoWeeksAgo         time.Time
	seriesStart         time.Time
	previousSeriesStart time.Time
	activityStart       time.Time
}

func dashboardWindowsFor(now time.Time) dashboardWindows {
	tomorrow := DayStart(now).AddDate(0, 0, 1)
	seriesStart := tomorrow.AddDate(0, 0, -dashboardSeriesDays)
	return dashboardWindows{
		tomorrow:            tomorrow,
		weekAgo:             tomorrow.AddDate(0, 0, -7),
		twoWeeksAgo:         tomorrow.AddDate(0, 0, -14),
		seriesStart:         seriesStart,
		previousSeriesStart: seriesStart.AddDate(0, 0, -dashboardSeriesDays),
		activityStart:       tomorrow.AddDate(0, 0, -7*dashboardActivityWeeks),
	}
}

// Dashboard computes the home rollup as of now in currency over the
// loaded links, whose titles and creators name the breakdown rows.
func (m Metrics) Dashboard(ctx context.Context, now time.Time, currency models.Currency, links []models.CatalogLink) (Dashboard, error) {
	windows := dashboardWindowsFor(now)
	quotes, err := m.QuoteDashboardRows(ctx, Range{
		Start: earliestTime(windows.previousSeriesStart, windows.activityStart), End: windows.tomorrow,
	})
	if err != nil {
		return Dashboard{}, err
	}
	sessionsNow, err := m.Sessions(ctx, Range{Start: windows.weekAgo, End: windows.tomorrow})
	if err != nil {
		return Dashboard{}, err
	}
	sessionsBefore, err := m.Sessions(ctx, Range{Start: windows.twoWeeksAgo, End: windows.weekAgo})
	if err != nil {
		return Dashboard{}, err
	}
	weekEvents, err := m.WeeklyEvents(ctx, windows.activityStart, dashboardActivityWeeks)
	if err != nil {
		return Dashboard{}, err
	}
	repNames, linkNames := dashboardNames(links)
	return rollupDashboard(quotes, weekEvents, sessionsNow, sessionsBefore, currency, repNames, linkNames, windows), nil
}

func dashboardNames(links []models.CatalogLink) (map[int64]string, map[int64]string) {
	repNames := map[int64]string{}
	linkNames := map[int64]string{}
	for _, link := range links {
		linkNames[link.ID] = link.Title
		if link.ClientLabel != nil && *link.ClientLabel != "" {
			linkNames[link.ID] = *link.ClientLabel
		}
		if link.CreatedByMember != nil && link.CreatedByMember.User != nil {
			repNames[link.CreatedByMemberID] = link.CreatedByMember.User.Name
		}
	}
	return repNames, linkNames
}

func rollupDashboard(quotes []models.QuoteRequest, weekEvents []WeekActivity, sessionsNow, sessionsBefore int64, currency models.Currency, repNames, linkNames map[int64]string, windows dashboardWindows) Dashboard {
	loc := Location()
	weeks := make([]DashboardWeek, len(weekEvents))
	for i, event := range weekEvents {
		weeks[i].Start = event.Start.Format(time.DateOnly)
		weeks[i].Opens = event.Opens
		weeks[i].Views = event.Views
	}

	var quotesNow, quotesBefore, valueNow, valueBefore, countedNow, countedBefore int64
	series := DashboardRevenue{Currency: currency, Points: make([]RevenuePoint, dashboardSeriesDays)}
	for i := range series.Points {
		series.Points[i].Date = windows.seriesStart.AddDate(0, 0, i).Format(time.DateOnly)
	}
	statuses := map[models.QuoteStatus]int64{}
	byRep := map[int64]int64{}
	byLink := map[int64]int64{}
	for _, quote := range quotes {
		at := quote.CreatedAt.In(loc)
		if !at.Before(windows.tomorrow) {
			continue
		}
		sameCurrency := quote.Currency == currency && quote.TotalCents > 0

		switch {
		case !at.Before(windows.weekAgo):
			quotesNow++
			if sameCurrency {
				valueNow += quote.TotalCents
				countedNow++
			}
		case !at.Before(windows.twoWeeksAgo):
			quotesBefore++
			if sameCurrency {
				valueBefore += quote.TotalCents
				countedBefore++
			}
		}

		if !at.Before(windows.activityStart) {
			if index := int(at.Sub(windows.activityStart).Hours()/24) / 7; index >= 0 && index < len(weeks) {
				weeks[index].Quotes++
			}
		}

		if at.Before(windows.seriesStart) {
			if sameCurrency {
				series.PreviousCents += quote.TotalCents
			}
			continue
		}
		statuses[quote.Status]++
		byRep[quote.RepMemberID]++
		byLink[quote.CatalogLinkID]++
		if sameCurrency {
			series.TotalCents += quote.TotalCents
			day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
			series.Points[int(day.Sub(windows.seriesStart).Hours()/24+0.5)].TotalCents += quote.TotalCents
		}
	}

	return Dashboard{
		KPIs: DashboardKPIs{
			Quotes:     KPI{Current: quotesNow, Previous: quotesBefore},
			Conversion: KPI{Current: percent(quotesNow, sessionsNow), Previous: percent(quotesBefore, sessionsBefore)},
			Average:    KPI{Current: average(valueNow, countedNow), Previous: average(valueBefore, countedBefore)},
		},
		Revenue: series,
		Statuses: []Share{
			{Label: string(models.QuoteNew), Quotes: statuses[models.QuoteNew]},
			{Label: string(models.QuoteContacted), Quotes: statuses[models.QuoteContacted]},
			{Label: string(models.QuoteClosed), Quotes: statuses[models.QuoteClosed]},
		},
		ByRep:    topShares(byRep, repNames),
		ByLink:   topShares(byLink, linkNames),
		Activity: weeks,
	}
}

func earliestTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func percent(part, whole int64) int64 {
	if whole == 0 {
		return 0
	}
	return part * 100 / whole
}

func average(total, count int64) int64 {
	if count == 0 {
		return 0
	}
	return total / count
}

func topShares(counts map[int64]int64, names map[int64]string) []Share {
	out := make([]Share, 0, len(counts))
	for id, n := range counts {
		label := names[id]
		if label == "" {
			label = "Sin nombre"
		}
		out = append(out, Share{Label: label, Quotes: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Quotes != out[j].Quotes {
			return out[i].Quotes > out[j].Quotes
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > dashboardBreakdownSize {
		rest := Share{Label: "Otros"}
		for _, row := range out[dashboardBreakdownSize-1:] {
			rest.Quotes += row.Quotes
		}
		out = append(out[:dashboardBreakdownSize-1], rest)
	}
	return out
}
