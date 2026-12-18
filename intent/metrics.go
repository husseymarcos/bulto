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
// every call, and DayStart runs inside every dashboard window and
// range parse, so a fresh load per call was pure overhead.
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

// quotesInRange is the one quote-range query every tally starts from:
// the caller's visible-to builder narrowed to this link set and range.
func (m Metrics) quotesInRange(rng Range) *model.Builder[models.QuoteRequest] {
	return m.quotes().
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End)
}

// analyticsEventTypes are the beacon event types the analytics rollups
// tally. quote_submit is excluded: quotes are counted from the quote
// rows themselves (see quoteTallies), never from events.
var analyticsEventTypes = []string{
	string(models.EventLinkOpen), string(models.EventProductView),
	string(models.EventAddToCart), string(models.EventSearch),
}

// Event buckets: the single mapping from event type to tally slot that
// every rollup (totals, daily series, weekly activity) shares.
const (
	bucketOpens = iota
	bucketProductViews
	bucketAddToCart
	bucketSearches
	bucketCount
)

func eventBucket(eventType models.EventType) (int, bool) {
	switch eventType {
	case models.EventLinkOpen:
		return bucketOpens, true
	case models.EventProductView:
		return bucketProductViews, true
	case models.EventAddToCart:
		return bucketAddToCart, true
	case models.EventSearch:
		return bucketSearches, true
	default:
		return 0, false
	}
}

// counts are the event totals in a range. Sessions counts distinct
// buyer session hashes across every event type.
type counts struct {
	Opens        int64
	ProductViews int64
	AddToCart    int64
	Searches     int64
	Sessions     int64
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
		WhereIn("event_type", analyticsEventTypes).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type", "catalog_link_id").
		Get[eventTypeLinkCount](ctx)
}

// tallyEventCounts folds one grouped event scan into the range totals
// and the per-link opens in a single pass over the shared buckets.
func tallyEventCounts(rows []eventTypeLinkCount) (counts, map[int64]int64) {
	var byType [bucketCount]int64
	opensByLink := map[int64]int64{}
	for _, row := range rows {
		bucket, ok := eventBucket(models.EventType(row.EventType))
		if !ok {
			continue
		}
		byType[bucket] += row.Total
		if bucket == bucketOpens {
			opensByLink[row.CatalogLinkID] += row.Total
		}
	}
	return counts{
		Opens: byType[bucketOpens], ProductViews: byType[bucketProductViews],
		AddToCart: byType[bucketAddToCart], Searches: byType[bucketSearches],
	}, opensByLink
}

// countsAndOpensByLink tallies the range totals and the per-link opens
// from a single grouped event scan plus the distinct-sessions scan.
func (m Metrics) countsAndOpensByLink(ctx context.Context, rng Range) (counts, map[int64]int64, error) {
	rows, err := m.eventTypeLinkCounts(ctx, rng)
	if err != nil {
		return counts{}, nil, err
	}
	tallied, opensByLink := tallyEventCounts(rows)
	tallied.Sessions, err = m.sessions(ctx, rng)
	if err != nil {
		return counts{}, nil, err
	}
	return tallied, opensByLink, nil
}

// sessions counts distinct buyer session hashes in a range.
func (m Metrics) sessions(ctx context.Context, rng Range) (int64, error) {
	n, err := m.events(rng).CountDistinct(ctx, "session_hash")
	return int64(n), err
}

// productViews counts product_view events per product in a range.
func (m Metrics) productViews(ctx context.Context, rng Range) (map[int64]int64, error) {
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

// productActivity joins per-product views with per-product quotes
// (counted once per quote, see quoteTallies) and catalog rows, most
// viewed first.
type ProductActivity struct {
	ProductID   int64  `json:"product_id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	StockStatus string `json:"stock_status"`
	Views       int64  `json:"views"`
	Quotes      int64  `json:"quotes"`
}

func (m Metrics) productActivity(ctx context.Context, rng Range, productQuotes map[int64]int64) ([]ProductActivity, error) {
	views, err := m.productViews(ctx, rng)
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

// quoteDashboardRows loads only the quote columns the dashboard buckets
// on. The full rows carry the items JSON snapshot and buyer fields the
// dashboard never reads, so projecting them out keeps a wide window of
// quotes cheap to scan.
func (m Metrics) quoteDashboardRows(ctx context.Context, rng Range) ([]models.QuoteRequest, error) {
	return m.quotesInRange(rng).
		Select("catalog_link_id", "rep_member_id", "currency", "total_cents", "status", "created_at").
		Get[models.QuoteRequest](ctx)
}

// quoteStats aggregates the quotes in a range. ByProduct counts each
// quote once per product from its item snapshot, so orders placed
// before event tracking shipped cannot invent zero-quote signals the
// way quote_submit events alone would.
type quoteStats struct {
	Total     int64
	ByLink    map[int64]int64
	ByRep     map[int64]int64
	ByProduct map[int64]int64
}

func (m Metrics) quoteTallies(ctx context.Context, rng Range) (quoteStats, error) {
	stats := quoteStats{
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
	rows, err := m.quotesInRange(rng).
		Select("catalog_link_id", "rep_member_id", "items_json").
		Get[quoteRow](ctx)
	if err != nil {
		return quoteStats{}, err
	}
	seen := map[int64]bool{}
	var items []quoteItemRef
	for _, row := range rows {
		stats.Total++
		stats.ByLink[row.CatalogLinkID]++
		stats.ByRep[row.RepMemberID]++
		if err := json.Unmarshal([]byte(row.ItemsJSON), &items); err != nil {
			return quoteStats{}, err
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

// recent returns the latest opens and product views in a range, newest
// first. quote_submit rows are excluded: one row per quoted product
// would let a single order crowd every follow-up signal out of the feed.
func (m Metrics) recent(ctx context.Context, rng Range, limit int) ([]models.CatalogEvent, error) {
	return m.events(rng).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		With("catalog_link", "product").
		OrderByDesc("occurred_at").OrderByDesc("id").
		Limit(limit).Get(ctx)
}

// weekActivity is one calendar week's opens and product views.
type weekActivity struct {
	Start time.Time
	Opens int64
	Views int64
}

// weeklyEvents counts opens and views per week for weeks weeks starting
// at from, in a single grouped query instead of one count per week and
// type. Days are calendar days in Location: occurred_at is stored in
// UTC and the zone is UTC-3 year-round, so the SQL day shift below is
// exact for every date the dashboards can show.
func (m Metrics) weeklyEvents(ctx context.Context, from time.Time, weeks int) ([]weekActivity, error) {
	out := make([]weekActivity, weeks)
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
		bucket, ok := eventBucket(models.EventType(row.EventType))
		if !ok || bucket > bucketProductViews {
			continue
		}
		if bucket == bucketOpens {
			out[index].Opens += row.Total
		} else {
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

// addEvent folds one grouped event total into the day's bucket.
func (p *DailyPoint) addEvent(eventType models.EventType, total int64) {
	bucket, ok := eventBucket(eventType)
	if !ok {
		return
	}
	switch bucket {
	case bucketOpens:
		p.Opens += total
	case bucketProductViews:
		p.ProductViews += total
	case bucketAddToCart:
		p.AddToCart += total
	case bucketSearches:
		p.Searches += total
	}
}

// dailySeries is the chart's zero-filled per-day series for rng: opens,
// product views, cart adds, searches, and quotes per calendar day in
// Location. It groups in SQL by UTC day and hour — timestamps are
// stored as UTC text, so substr reads them directly — and merges hours
// before 03:00 UTC into the previous local day (Location is UTC-3
// year-round) in Go, once per distinct day. Grouping in SQL instead of
// bucketing each row through DayStart keeps the series to two queries
// however wide the range is, and quotes keep the visible-to scope, so
// the series total always matches the page totals.
func (m Metrics) dailySeries(ctx context.Context, rng Range) ([]DailyPoint, error) {
	loc := Location()
	fromDay := DayStart(rng.Start)
	if parsed, err := time.ParseInLocation(time.DateOnly, rng.From, loc); err == nil {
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
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", analyticsEventTypes).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type", "day", "hour").
		Get[dayCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range eventRows {
		if i, ok := index[localDay(row.Day, row.Hour)]; ok {
			out[i].addEvent(models.EventType(row.EventType), row.Total)
		}
	}

	// Select converts the visible-to builder to a raw query keeping its
	// scope; the projection is unused because grouping is by day/hour.
	type quoteDayCount struct {
		Day   string
		Hour  string
		Total int64
	}
	quoteRows, err := m.quotesInRange(rng).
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

const (
	recentLimit      = 20
	topProductsLimit = 10
)

// zeroQuoteMinViews is the view count at which a product with no quotes
// in range becomes a pricing or stock signal worth surfacing.
const zeroQuoteMinViews = 5

// LinkStat is one link's opens and quotes in the range, with its rep.
type LinkStat struct {
	LinkID      int64   `json:"link_id"`
	Title       string  `json:"title"`
	ClientLabel *string `json:"client_label"`
	RepMemberID int64   `json:"rep_member_id"`
	RepName     string  `json:"rep_name"`
	Opens       int64   `json:"opens"`
	Quotes      int64   `json:"quotes"`
}

// RepStat is one rep's opens and quotes in the range.
type RepStat struct {
	MemberID int64  `json:"member_id"`
	Name     string `json:"name"`
	Opens    int64  `json:"opens"`
	Quotes   int64  `json:"quotes"`
}

// RecentEvent is one recent open or product view with its link and
// product flattened onto the row.
type RecentEvent struct {
	EventType   string    `json:"event_type"`
	OccurredAt  time.Time `json:"occurred_at"`
	LinkID      int64     `json:"link_id"`
	LinkTitle   string    `json:"link_title"`
	ClientLabel *string   `json:"client_label"`
	ProductID   *int64    `json:"product_id"`
	ProductSKU  *string   `json:"product_sku"`
	ProductName *string   `json:"product_name"`
}

// AnalyticsReport is the whole analytics rollup for a range: headline
// totals, the zero-filled daily series, per-link and per-rep activity,
// product signals, and the recent feed. ByRep, TopProducts, and
// ZeroQuoteProducts are admin-only: reps get nil slices for them, so
// callers can gate the props on the same flag they scoped the reads
// with.
type AnalyticsReport struct {
	Totals            Totals
	Series            []DailyPoint
	ByLink            []LinkStat
	ByRep             []RepStat
	TopProducts       []ProductActivity
	ZeroQuoteProducts []ProductActivity
	Recent            []RecentEvent
}

// Analytics computes the analytics report for rng over the scoped links
// (the same link set this Metrics was built with, loaded for their
// titles and creators). The reads are independent aggregates over the
// same range, so they run concurrently; errors still surface in a
// fixed precedence (members, counts, quotes, series, recent, products).
// Product activity needs the quote tallies' per-product counts, so for
// admins it starts as soon as those land while the rest are still
// running. Links with no opens and no quotes never appear in ByLink.
func (m Metrics) Analytics(ctx context.Context, rng Range, links []models.CatalogLink, admin bool) (AnalyticsReport, error) {
	var wg sync.WaitGroup
	var members []models.WorkspaceMember
	var membersErr error
	var tallied counts
	var opensByLink map[int64]int64
	var countsErr error
	var tallies quoteStats
	var quotesErr error
	var series []DailyPoint
	var seriesErr error
	var recentRows []models.CatalogEvent
	var recentErr error
	var activity []ProductActivity
	var activityErr error
	quotesDone := make(chan struct{})

	wg.Add(5)
	go func() {
		defer wg.Done()
		members, membersErr = m.members(ctx)
	}()
	go func() {
		defer wg.Done()
		tallied, opensByLink, countsErr = m.countsAndOpensByLink(ctx, rng)
	}()
	go func() {
		defer wg.Done()
		tallies, quotesErr = m.quoteTallies(ctx, rng)
		close(quotesDone)
	}()
	go func() {
		defer wg.Done()
		series, seriesErr = m.dailySeries(ctx, rng)
	}()
	go func() {
		defer wg.Done()
		recentRows, recentErr = m.recent(ctx, rng, recentLimit)
	}()

	<-quotesDone
	if admin && quotesErr == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			activity, activityErr = m.productActivity(ctx, rng, tallies.ByProduct)
		}()
	}
	wg.Wait()

	for _, err := range []error{membersErr, countsErr, quotesErr, seriesErr, recentErr, activityErr} {
		if err != nil {
			return AnalyticsReport{}, err
		}
	}

	memberNames := map[int64]string{}
	for _, member := range members {
		name := ""
		if member.User != nil {
			name = member.User.Name
		}
		memberNames[member.ID] = name
	}

	byLink := make([]LinkStat, 0, len(links))
	opensByRep := map[int64]int64{}
	for _, link := range links {
		opensByRep[link.CreatedByMemberID] += opensByLink[link.ID]
		if opensByLink[link.ID] == 0 && tallies.ByLink[link.ID] == 0 {
			continue
		}
		byLink = append(byLink, LinkStat{
			LinkID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel,
			RepMemberID: link.CreatedByMemberID, RepName: memberNames[link.CreatedByMemberID],
			Opens: opensByLink[link.ID], Quotes: tallies.ByLink[link.ID],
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

	report := AnalyticsReport{
		Totals: Totals{
			Opens: tallied.Opens, ProductViews: tallied.ProductViews, AddToCart: tallied.AddToCart,
			Searches: tallied.Searches, Quotes: tallies.Total, Sessions: tallied.Sessions,
		},
		Series: series,
		ByLink: byLink,
		Recent: mapRecentEvents(recentRows),
	}
	if admin {
		report.ByRep = repActivity(opensByRep, tallies.ByRep, memberNames)
		report.TopProducts, report.ZeroQuoteProducts = topAndZeroQuoteProducts(activity)
	}
	return report, nil
}

func (m Metrics) members(ctx context.Context) ([]models.WorkspaceMember, error) {
	return model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", m.workspaceID).With("user").Get(ctx)
}

func repActivity(opensByRep, quotesByRep map[int64]int64, memberNames map[int64]string) []RepStat {
	ids := map[int64]bool{}
	for id := range opensByRep {
		ids[id] = true
	}
	for id := range quotesByRep {
		ids[id] = true
	}
	stats := []RepStat{}
	for id := range ids {
		if opensByRep[id] == 0 && quotesByRep[id] == 0 {
			continue
		}
		stats = append(stats, RepStat{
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

// topAndZeroQuoteProducts splits the sorted product activity into the
// most-viewed products and the viewed-but-never-quoted pricing signals.
func topAndZeroQuoteProducts(activity []ProductActivity) (top, zeroQuote []ProductActivity) {
	top = []ProductActivity{}
	zeroQuote = []ProductActivity{}
	for _, row := range activity {
		if row.Views > 0 && len(top) < topProductsLimit {
			top = append(top, row)
		}
		if row.Views >= zeroQuoteMinViews && row.Quotes == 0 && len(zeroQuote) < topProductsLimit {
			zeroQuote = append(zeroQuote, row)
		}
	}
	return top, zeroQuote
}

func mapRecentEvents(rows []models.CatalogEvent) []RecentEvent {
	recent := make([]RecentEvent, 0, len(rows))
	for _, row := range rows {
		item := RecentEvent{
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
	return recent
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
	quotes, err := m.quoteDashboardRows(ctx, Range{
		Start: earliestTime(windows.previousSeriesStart, windows.activityStart), End: windows.tomorrow,
	})
	if err != nil {
		return Dashboard{}, err
	}
	sessionsNow, err := m.sessions(ctx, Range{Start: windows.weekAgo, End: windows.tomorrow})
	if err != nil {
		return Dashboard{}, err
	}
	sessionsBefore, err := m.sessions(ctx, Range{Start: windows.twoWeeksAgo, End: windows.weekAgo})
	if err != nil {
		return Dashboard{}, err
	}
	weekEvents, err := m.weeklyEvents(ctx, windows.activityStart, dashboardActivityWeeks)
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

func rollupDashboard(quotes []models.QuoteRequest, weekEvents []weekActivity, sessionsNow, sessionsBefore int64, currency models.Currency, repNames, linkNames map[int64]string, windows dashboardWindows) Dashboard {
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
