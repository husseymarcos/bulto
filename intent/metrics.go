package intent

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const maxRangeDays = 366

// rangeUTCOffsetHours is rangeTimeZone's offset. Argentina has kept
// UTC-3 year-round since 2009.
const rangeUTCOffsetHours = -3

// rangeTimeZone is the calendar timezone for dashboard date ranges. The
// page presets and timestamps use the same zone, so a day on screen is
// the day the server filters. Stored timestamps remain UTC.
const rangeTimeZone = "America/Argentina/Buenos_Aires"

// cachedLocation loads the zone once: LoadLocation re-reads tzdata on
// every call.
var cachedLocation = sync.OnceValue(func() *time.Location {
	if loc, err := time.LoadLocation(rangeTimeZone); err == nil {
		return loc
	}
	return time.FixedZone(rangeTimeZone, rangeUTCOffsetHours*60*60)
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
// Both ends fall on midnight in Location: metrics are kept per day.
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

// Metrics is what one member may read about buyer activity on a set of
// links. An admin sees every quote on those links; a rep sees only the
// quotes attributed to them, and none of the admin-only breakdowns. The
// links must already be the ones the member may see (see handlers/admin
// Access).
//
// Counts come from the daily rollup tables, which database triggers keep
// in step with catalog_events and quote_requests.
type Metrics struct {
	member            models.WorkspaceMember
	links             []models.CatalogLink
	linkIDs           []int64
	allWorkspaceLinks bool
}

func NewMetrics(member models.WorkspaceMember, links []models.CatalogLink) Metrics {
	linkIDs := make([]int64, 0, len(links))
	for _, link := range links {
		linkIDs = append(linkIDs, link.ID)
	}
	return Metrics{member: member, links: links, linkIDs: linkIDs}
}

// AllWorkspaceLinks tells Metrics that links already contains every catalog
// link in the workspace (an unfiltered admin read), so workspace-scoped
// queries may omit the redundant catalog_link_id IN (...) predicate while
// still short-circuiting when len(links) == 0. Callers must only opt in when
// links came from an unfiltered admin query; non-admins are ignored.
func (m Metrics) AllWorkspaceLinks() Metrics {
	if m.member.IsAdmin() {
		m.allWorkspaceLinks = true
	}
	return m
}

// daily reads one rollup table over the scoped links and rng's days.
func (m Metrics) daily(table string, rng Range) *db.Query {
	loc := Location()
	q := db.Table(table).
		WhereEq("workspace_id", m.member.WorkspaceID)
	if !m.allWorkspaceLinks {
		q = q.WhereIn("catalog_link_id", m.linkIDs)
	}
	return q.
		WhereGe("local_day", rng.Start.In(loc).Format(time.DateOnly)).
		WhereLt("local_day", rng.End.In(loc).Format(time.DateOnly))
}

// dailyQuotes is daily narrowed to the quotes the member may see.
func (m Metrics) dailyQuotes(table string, rng Range) *db.Query {
	q := m.daily(table, rng).WhereGt("quote_count", 0)
	if !m.member.IsAdmin() {
		q = q.WhereEq("rep_member_id", m.member.ID)
	}
	return q
}

func (m Metrics) events(rng Range) *model.Builder[models.CatalogEvent] {
	q := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", m.member.WorkspaceID)
	if !m.allWorkspaceLinks {
		q = q.WhereIn("catalog_link_id", m.linkIDs)
	}
	return q.
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End)
}

// analyticsEventTypes are the beacon event types the analytics rollups
// tally. quote_submit is excluded: quotes are counted from the quote
// rows themselves (see quoteTallies), never from events.
var analyticsEventTypes = []string{
	string(models.EventLinkOpen), string(models.EventProductView),
	string(models.EventAddToCart), string(models.EventSearch),
}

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

// eventGroup is one grouped cell of the analytics event scan: events of
// one type on one link on one calendar day in Location. Grouping by
// local day keeps the cell count at types x links x days however many
// events the range holds.
type eventGroup struct {
	EventType     string
	CatalogLinkID int64
	Day           string
	Total         int64
}

// eventGroups reads the range by link, type, and local day, so the
// totals, per-link opens, and daily series all fold from one query.
func (m Metrics) eventGroups(ctx context.Context, rng Range) ([]eventGroup, error) {
	if len(m.linkIDs) == 0 {
		return nil, nil
	}
	return m.daily("daily_event_counts", rng).
		Select("catalog_link_id").
		Select("event_type").
		SelectRaw("local_day as day").
		SelectRaw("event_count as total").
		WhereIn("event_type", analyticsEventTypes).
		WhereGt("event_count", 0).
		Get[eventGroup](ctx)
}

// foldEventGroups folds one grouped event scan into the range totals,
// the per-link opens, and the daily series event buckets in a single
// pass over the shared buckets. Sessions is left zero: distinct
// sessions cannot fold from grouped counts and run as their own scan.
func foldEventGroups(rows []eventGroup, series []DailyPoint, index map[string]int) (counts, map[int64]int64) {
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
		if i, ok := index[row.Day]; ok {
			series[i].addEvent(models.EventType(row.EventType), row.Total)
		}
	}
	return counts{
		Opens: byType[bucketOpens], ProductViews: byType[bucketProductViews],
		AddToCart: byType[bucketAddToCart], Searches: byType[bucketSearches],
	}, opensByLink
}

// sessions counts distinct buyer session hashes in a range.
func (m Metrics) sessions(ctx context.Context, rng Range) (int64, error) {
	if len(m.linkIDs) == 0 {
		return 0, nil
	}
	n, err := m.daily("daily_sessions", rng).
		WhereGt("event_count", 0).
		CountDistinct(ctx, "session_hash")
	return int64(n), err
}

type productViewCount struct {
	ProductID int64
	Total     int64
}

func (m Metrics) productViews(ctx context.Context, rng Range) (map[int64]int64, error) {
	if len(m.linkIDs) == 0 {
		return map[int64]int64{}, nil
	}
	rows, err := m.daily("daily_product_views", rng).
		Select("product_id").
		SelectRaw("sum(view_count) as total").
		WhereGt("view_count", 0).
		GroupBy("product_id").
		Get[productViewCount](ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		out[row.ProductID] = row.Total
	}
	return out, nil
}

// productActivity joins per-product views (scanned independently, see
// Analytics) with per-product quotes (counted once per quote, see
// quoteTallies) and catalog rows, most viewed first.
type ProductActivity struct {
	ProductID   int64  `json:"product_id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	StockStatus string `json:"stock_status"`
	Views       int64  `json:"views"`
	Quotes      int64  `json:"quotes"`
}

type productViewRank struct {
	id    int64
	views int64
}

func topProductIDsWithTies(items []productViewRank, limit int) []int64 {
	if len(items) == 0 {
		return nil
	}
	if len(items) <= limit {
		ids := make([]int64, len(items))
		for i, item := range items {
			ids[i] = item.id
		}
		return ids
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].views > items[j].views
	})
	cutoff := items[limit-1].views
	ids := make([]int64, 0, limit)
	for _, item := range items {
		if item.views < cutoff {
			break
		}
		ids = append(ids, item.id)
	}
	return ids
}

// selectProductActivityIDs returns the union of candidate product IDs that can
// appear in TopProducts (top 10 by views + ties) or ZeroQuoteProducts (top 10
// by views with Views >= zeroQuoteMinViews && Quotes == 0 + ties). Products
// with zero views can never appear in either list and are dropped before
// querying products.
func selectProductActivityIDs(views, productQuotes map[int64]int64) []int64 {
	viewed := make([]productViewRank, 0, len(views))
	zeroQuoted := make([]productViewRank, 0, len(views))
	for id, v := range views {
		if v <= 0 {
			continue
		}
		rank := productViewRank{id: id, views: v}
		viewed = append(viewed, rank)
		if v >= zeroQuoteMinViews && productQuotes[id] == 0 {
			zeroQuoted = append(zeroQuoted, rank)
		}
	}
	if len(viewed) == 0 {
		return nil
	}
	topIDs := topProductIDsWithTies(viewed, topProductsLimit)
	zeroIDs := topProductIDsWithTies(zeroQuoted, topProductsLimit)
	seen := make(map[int64]bool, len(topIDs)+len(zeroIDs))
	ids := make([]int64, 0, len(topIDs)+len(zeroIDs))
	for _, id := range topIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, id := range zeroIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func (m Metrics) productActivity(ctx context.Context, views, productQuotes map[int64]int64) ([]ProductActivity, error) {
	ids := selectProductActivityIDs(views, productQuotes)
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
		WhereEq("workspace_id", m.member.WorkspaceID).WhereIn("id", ids).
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

type quoteStats struct {
	Total     int64
	ByLink    map[int64]int64
	ByRep     map[int64]int64
	ByProduct map[int64]int64
	// ByDay counts quotes per calendar day in Location.
	ByDay map[string]int64
}

func (m Metrics) quoteTallies(ctx context.Context, rng Range, includeProducts bool) (quoteStats, error) {
	stats := quoteStats{
		ByLink:    map[int64]int64{},
		ByRep:     map[int64]int64{},
		ByProduct: map[int64]int64{},
		ByDay:     map[string]int64{},
	}
	if len(m.linkIDs) == 0 {
		return stats, nil
	}
	type quoteRollupRow struct {
		CatalogLinkID int64
		RepMemberID   int64
		LocalDay      string
		Total         int64
	}
	rows, err := m.dailyQuotes("daily_quote_rollups", rng).
		Select("catalog_link_id", "rep_member_id", "local_day").
		SelectRaw("sum(quote_count) as total").
		GroupBy("catalog_link_id", "rep_member_id", "local_day").
		Get[quoteRollupRow](ctx)
	if err != nil {
		return quoteStats{}, err
	}
	for _, row := range rows {
		stats.Total += row.Total
		stats.ByLink[row.CatalogLinkID] += row.Total
		stats.ByRep[row.RepMemberID] += row.Total
		stats.ByDay[row.LocalDay] += row.Total
	}
	if includeProducts {
		type productQuoteRow struct {
			ProductID int64
			Total     int64
		}
		prodRows, err := m.dailyQuotes("daily_product_quotes", rng).
			Select("product_id").
			SelectRaw("sum(quote_count) as total").
			GroupBy("product_id").
			Get[productQuoteRow](ctx)
		if err != nil {
			return quoteStats{}, err
		}
		for _, row := range prodRows {
			stats.ByProduct[row.ProductID] = row.Total
		}
	}
	return stats, nil
}

func (m Metrics) recent(ctx context.Context, rng Range, limit int) ([]RecentEvent, error) {
	if len(m.linkIDs) == 0 {
		return []RecentEvent{}, nil
	}
	type recentEventRow struct {
		EventType     models.EventType
		OccurredAt    time.Time
		CatalogLinkID int64
		ProductID     *int64
	}
	rows, err := m.events(rng).
		Select("event_type", "occurred_at", "catalog_link_id", "product_id").
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		OrderByDesc("occurred_at").OrderByDesc("id").
		Limit(limit).Get[recentEventRow](ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []RecentEvent{}, nil
	}

	linksByID := make(map[int64]models.CatalogLink, len(m.links))
	for _, link := range m.links {
		linksByID[link.ID] = link
	}

	seenProducts := make(map[int64]bool, len(rows))
	productIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.ProductID != nil && !seenProducts[*row.ProductID] {
			seenProducts[*row.ProductID] = true
			productIDs = append(productIDs, *row.ProductID)
		}
	}

	type recentProduct struct {
		ID   int64
		SKU  string
		Name string
	}
	productsByID := make(map[int64]recentProduct, len(productIDs))
	if len(productIDs) > 0 {
		products, err := model.Query[models.Product]().
			WhereEq("workspace_id", m.member.WorkspaceID).
			WhereIn("id", productIDs).
			Select("id", "sku", "name").
			Get[recentProduct](ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range products {
			productsByID[p.ID] = p
		}
	}

	recent := make([]RecentEvent, 0, len(rows))
	for _, row := range rows {
		item := RecentEvent{
			EventType:  string(row.EventType),
			OccurredAt: row.OccurredAt,
			LinkID:     row.CatalogLinkID,
		}
		if link, ok := linksByID[row.CatalogLinkID]; ok {
			item.LinkTitle = link.Title
			item.ClientLabel = link.ClientLabel
		}
		if row.ProductID != nil {
			if p, ok := productsByID[*row.ProductID]; ok {
				id, sku, name := p.ID, p.SKU, p.Name
				item.ProductID = &id
				item.ProductSKU = &sku
				item.ProductName = &name
			}
		}
		recent = append(recent, item)
	}
	return recent, nil
}

type weekActivity struct {
	Start time.Time
	Opens int64
	Views int64
}

func (m Metrics) weeklyEvents(ctx context.Context, from time.Time, weeks int) ([]weekActivity, error) {
	out := make([]weekActivity, weeks)
	for i := range out {
		out[i].Start = from.AddDate(0, 0, 7*i)
	}
	if len(m.linkIDs) == 0 {
		return out, nil
	}
	type dayCount struct {
		EventType string
		Day       string
		Total     int64
	}
	rows, err := m.daily("daily_event_counts", Range{Start: from, End: from.AddDate(0, 0, 7*weeks)}).
		Select("event_type").
		SelectRaw("local_day as day").
		SelectRaw("sum(event_count) as total").
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		WhereGt("event_count", 0).
		GroupBy("event_type", "local_day").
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

// dailySkeleton builds the chart's zero-filled per-day series for rng
// plus the date-to-index map the grouped scans fold into. Event buckets
// come from the one grouped event scan (foldEventGroups) and quote
// buckets from the quote tallies' per-day counts, both already scoped
// the same way as the page totals, so the series always matches them.
func dailySkeleton(rng Range) ([]DailyPoint, map[string]int) {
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
	return out, index
}

const (
	recentLimit      = 20
	topProductsLimit = 10
)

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
// ZeroQuoteProducts are admin-only: reps get nil slices for them.
type AnalyticsReport struct {
	Totals            Totals
	Series            []DailyPoint
	ByLink            []LinkStat
	ByRep             []RepStat
	TopProducts       []ProductActivity
	ZeroQuoteProducts []ProductActivity
	Recent            []RecentEvent
}

// Analytics computes the analytics report for rng. The reads are
// independent aggregates over the same range, so they run
// concurrently: one grouped event scan feeds the totals, per-link
// opens, and series event buckets, distinct sessions run beside it
// (grouped counts cannot fold them), and the quote tallies bucket
// their own rows by day for the series. Errors still surface in a
// fixed precedence (members, counts, quotes, recent, products).
// Product activity needs the quote tallies' per-product counts, so for
// admins its lookup starts as soon as those land, with the per-product
// views already scanned in parallel. Links with no opens and no quotes
// never appear in ByLink.
func (m Metrics) Analytics(ctx context.Context, rng Range) (AnalyticsReport, error) {
	admin := m.member.IsAdmin()
	series, seriesIndex := dailySkeleton(rng)

	var wg sync.WaitGroup
	var memberNames map[int64]string
	var membersErr error
	var tallied counts
	var opensByLink map[int64]int64
	var scanErr error
	var sessionCount int64
	var sessionsErr error
	var tallies quoteStats
	var quotesErr error
	var recentRows []RecentEvent
	var recentErr error
	var views map[int64]int64
	var viewsErr error
	var activity []ProductActivity
	var activityErr error
	quotesDone := make(chan struct{})
	viewsDone := make(chan struct{})

	wg.Add(4)
	if admin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			memberNames, membersErr = m.members(ctx)
		}()
	}
	go func() {
		defer wg.Done()
		rows, err := m.eventGroups(ctx, rng)
		if err != nil {
			scanErr = err
			return
		}
		tallied, opensByLink = foldEventGroups(rows, series, seriesIndex)
	}()
	go func() {
		defer wg.Done()
		sessionCount, sessionsErr = m.sessions(ctx, rng)
	}()
	go func() {
		defer wg.Done()
		tallies, quotesErr = m.quoteTallies(ctx, rng, admin)
		close(quotesDone)
	}()
	go func() {
		defer wg.Done()
		recentRows, recentErr = m.recent(ctx, rng, recentLimit)
	}()
	if admin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			views, viewsErr = m.productViews(ctx, rng)
			close(viewsDone)
		}()
	} else {
		close(viewsDone)
	}

	<-quotesDone
	if admin && quotesErr == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-viewsDone
			if viewsErr != nil {
				activityErr = viewsErr
				return
			}
			activity, activityErr = m.productActivity(ctx, views, tallies.ByProduct)
		}()
	}
	wg.Wait()

	countsErr := scanErr
	if countsErr == nil {
		countsErr = sessionsErr
	}
	for _, err := range []error{membersErr, countsErr, quotesErr, recentErr, activityErr} {
		if err != nil {
			return AnalyticsReport{}, err
		}
	}
	tallied.Sessions = sessionCount
	for day, n := range tallies.ByDay {
		if i, ok := seriesIndex[day]; ok {
			series[i].Quotes += n
		}
	}

	if !admin {
		memberNames = map[int64]string{}
		if m.member.User != nil {
			memberNames[m.member.ID] = m.member.User.Name
		}
		for _, link := range m.links {
			if link.CreatedByMember != nil && link.CreatedByMember.User != nil {
				memberNames[link.CreatedByMemberID] = link.CreatedByMember.User.Name
			}
		}
	}

	byLink := make([]LinkStat, 0, len(m.links))
	opensByRep := map[int64]int64{}
	for _, link := range m.links {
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
		Recent: recentRows,
	}
	if admin {
		report.ByRep = repActivity(opensByRep, tallies.ByRep, memberNames)
		report.TopProducts, report.ZeroQuoteProducts = topAndZeroQuoteProducts(activity)
	}
	return report, nil
}

func (m Metrics) members(ctx context.Context) (map[int64]string, error) {
	type memberNameRow struct {
		ID   int64   `db:"id"`
		Name *string `db:"name"`
	}
	rows, err := db.Table("workspace_members").
		LeftJoin("users", "users.id", "=", "workspace_members.user_id").
		Select("workspace_members.id", "users.name").
		WhereEq("workspace_members.workspace_id", m.member.WorkspaceID).
		Get[memberNameRow](ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(rows))
	for _, row := range rows {
		name := ""
		if row.Name != nil {
			name = *row.Name
		}
		names[row.ID] = name
	}
	return names, nil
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

type dailyQuoteRow struct {
	CatalogLinkID    int64
	RepMemberID      int64
	LocalDay         string
	Currency         string
	Status           string
	QuoteCount       int64
	PricedQuoteCount int64
	TotalCents       int64
}

func (m Metrics) dashboardQuotes(ctx context.Context, rng Range) ([]dailyQuoteRow, error) {
	if len(m.linkIDs) == 0 {
		return nil, nil
	}
	return m.dailyQuotes("daily_quote_rollups", rng).
		Select("catalog_link_id", "rep_member_id", "local_day", "currency", "status", "quote_count", "priced_quote_count", "total_cents").
		Get[dailyQuoteRow](ctx)
}

// dashboardSessions counts distinct buyer session hashes for the current
// 7-day window [weekAgo, tomorrow) and previous 7-day window
// [twoWeeksAgo, weekAgo) in a single 14-day scan of daily_sessions.
func (m Metrics) dashboardSessions(ctx context.Context, twoWeeksAgo, weekAgo, tomorrow time.Time) (int64, int64, error) {
	if len(m.linkIDs) == 0 {
		return 0, 0, nil
	}
	weekAgoDay := weekAgo.In(Location()).Format(time.DateOnly)
	type sessionSplit struct {
		Current  int64 `db:"current"`
		Previous int64 `db:"previous"`
	}
	row, err := m.daily("daily_sessions", Range{Start: twoWeeksAgo, End: tomorrow}).
		WhereGt("event_count", 0).
		SelectRaw("COUNT(DISTINCT CASE WHEN local_day >= ? THEN session_hash END) AS current", weekAgoDay).
		SelectRaw("COUNT(DISTINCT CASE WHEN local_day < ? THEN session_hash END) AS previous", weekAgoDay).
		First[sessionSplit](ctx)
	if err != nil {
		return 0, 0, err
	}
	return row.Current, row.Previous, nil
}

// Dashboard computes the home rollup as of now in currency. The
// links' titles and creators name the breakdown rows, so load them with
// created_by_member.user for admins.
// The three underlying reads are independent, so they run concurrently
// with fixed error precedence (quotes, sessions, weekly events).
func (m Metrics) Dashboard(ctx context.Context, now time.Time, currency models.Currency) (Dashboard, error) {
	windows := dashboardWindowsFor(now)
	quoteStart := earliestTime(windows.previousSeriesStart, windows.activityStart)

	var (
		wg             sync.WaitGroup
		quotes         []dailyQuoteRow
		quotesErr      error
		sessionsNow    int64
		sessionsBefore int64
		sessionsErr    error
		weekEvents     []weekActivity
		weekEventsErr  error
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		quotes, quotesErr = m.dashboardQuotes(db.Concurrent(ctx), Range{Start: quoteStart, End: windows.tomorrow})
	}()
	go func() {
		defer wg.Done()
		sessionsNow, sessionsBefore, sessionsErr = m.dashboardSessions(db.Concurrent(ctx), windows.twoWeeksAgo, windows.weekAgo, windows.tomorrow)
	}()
	go func() {
		defer wg.Done()
		weekEvents, weekEventsErr = m.weeklyEvents(db.Concurrent(ctx), windows.activityStart, dashboardActivityWeeks)
	}()
	wg.Wait()

	for _, err := range []error{quotesErr, sessionsErr, weekEventsErr} {
		if err != nil {
			return Dashboard{}, err
		}
	}

	repNames, linkNames := dashboardNames(m.links)
	return rollupDashboard(quotes, weekEvents, sessionsNow, sessionsBefore, currency, repNames, linkNames, windows), nil
}

func rollupDashboard(rows []dailyQuoteRow, weekEvents []weekActivity, sessionsNow, sessionsBefore int64, currency models.Currency, repNames, linkNames map[int64]string, windows dashboardWindows) Dashboard {
	loc := Location()
	weeks := make([]DashboardWeek, len(weekEvents))
	for i, event := range weekEvents {
		weeks[i].Start = event.Start.Format(time.DateOnly)
		weeks[i].Opens = event.Opens
		weeks[i].Views = event.Views
	}

	tomorrowDay := windows.tomorrow.In(loc).Format(time.DateOnly)
	weekAgoDay := windows.weekAgo.In(loc).Format(time.DateOnly)
	twoWeeksAgoDay := windows.twoWeeksAgo.In(loc).Format(time.DateOnly)
	seriesStartDay := windows.seriesStart.In(loc).Format(time.DateOnly)
	activityStartDay := windows.activityStart.In(loc).Format(time.DateOnly)

	series := DashboardRevenue{Currency: currency, Points: make([]RevenuePoint, dashboardSeriesDays)}
	seriesIndex := make(map[string]int, dashboardSeriesDays)
	for i := range series.Points {
		day := windows.seriesStart.AddDate(0, 0, i).Format(time.DateOnly)
		series.Points[i].Date = day
		seriesIndex[day] = i
	}
	activityWeekByDay := make(map[string]int, 7*len(weeks))
	for i := range 7 * len(weeks) {
		day := windows.activityStart.AddDate(0, 0, i).Format(time.DateOnly)
		activityWeekByDay[day] = i / 7
	}

	var quotesNow, quotesBefore, valueNow, valueBefore, countedNow, countedBefore int64
	statuses := map[models.QuoteStatus]int64{}
	byRep := map[int64]int64{}
	byLink := map[int64]int64{}
	for _, row := range rows {
		if row.LocalDay >= tomorrowDay {
			continue
		}
		sameCurrency := models.Currency(row.Currency) == currency && row.TotalCents > 0

		switch {
		case row.LocalDay >= weekAgoDay:
			quotesNow += row.QuoteCount
			if sameCurrency {
				valueNow += row.TotalCents
				countedNow += row.PricedQuoteCount
			}
		case row.LocalDay >= twoWeeksAgoDay:
			quotesBefore += row.QuoteCount
			if sameCurrency {
				valueBefore += row.TotalCents
				countedBefore += row.PricedQuoteCount
			}
		}

		if row.LocalDay >= activityStartDay {
			if index, ok := activityWeekByDay[row.LocalDay]; ok {
				weeks[index].Quotes += row.QuoteCount
			}
		}

		if row.LocalDay < seriesStartDay {
			if sameCurrency {
				series.PreviousCents += row.TotalCents
			}
			continue
		}
		statuses[models.QuoteStatus(row.Status)] += row.QuoteCount
		byRep[row.RepMemberID] += row.QuoteCount
		byLink[row.CatalogLinkID] += row.QuoteCount
		if sameCurrency {
			series.TotalCents += row.TotalCents
			if idx, ok := seriesIndex[row.LocalDay]; ok {
				series.Points[idx].TotalCents += row.TotalCents
			}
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
