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
	rawScan     bool
}

func NewMetrics(workspaceID int64, linkIDs []int64, quotes func() *model.Builder[models.QuoteRequest]) Metrics {
	return Metrics{workspaceID: workspaceID, linkIDs: linkIDs, quotes: quotes}
}

// WithRawScan returns a copy of Metrics that bypasses materialized daily
// rollup tables and scans raw catalog_events and quote_requests directly.
func (m Metrics) WithRawScan() Metrics {
	m.rawScan = true
	return m
}

// dayWindow returns the [fromDay, endDay) YYYY-MM-DD local calendar
// bounds when rng's Start and End both sit on local midnight in
// Location. When either bound is sub-day, ok is false so callers fall
// back to raw timestamp scans.
func dayWindow(rng Range) (fromDay, endDay string, ok bool) {
	if rng.Start.IsZero() || rng.End.IsZero() {
		return "", "", false
	}
	if !rng.Start.Equal(DayStart(rng.Start)) || !rng.End.Equal(DayStart(rng.End)) {
		return "", "", false
	}
	loc := Location()
	return rng.Start.In(loc).Format(time.DateOnly), rng.End.In(loc).Format(time.DateOnly), true
}

type quoteRollupScope struct {
	supported   bool
	repMemberID *int64
}

// quoteRollupScope inspects the caller's quote builder to determine if
// it is a standard workspace-wide or single-rep visibility scope (as
// built by models.QuoteRequestsVisibleTo). Any other custom predicate
// returns supported=false so the caller falls back to the raw table.
func (m Metrics) quoteRollupScope(ctx context.Context) quoteRollupScope {
	if m.quotes == nil {
		return quoteRollupScope{}
	}
	sqlStr, args, err := m.quotes().ToSQL(ctx)
	if err != nil {
		return quoteRollupScope{}
	}
	norm := strings.ToLower(strings.TrimSpace(sqlStr))
	norm = strings.ReplaceAll(norm, `"`, "")
	norm = strings.ReplaceAll(norm, "quote_requests.", "")
	norm = strings.Join(strings.Fields(norm), " ")
	switch {
	case strings.HasSuffix(norm, " where workspace_id = ?") && len(args) == 1:
		if wsID, ok := asInt64(args[0]); ok && wsID == m.workspaceID {
			return quoteRollupScope{supported: true}
		}
	case strings.HasSuffix(norm, " where workspace_id = ? and rep_member_id = ?") && len(args) == 2:
		wsID, ok1 := asInt64(args[0])
		repID, ok2 := asInt64(args[1])
		if ok1 && ok2 && wsID == m.workspaceID {
			return quoteRollupScope{supported: true, repMemberID: &repID}
		}
	}
	return quoteRollupScope{}
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	default:
		return 0, false
	}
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

// localDayCaseExpr buckets a stored UTC timestamp by its calendar day
// in Location (UTC-3 year-round) from substr slices of the text
// timestamp, calling date() only for the pre-03:00 slice that belongs
// to the previous local day. Applying date(occurred_at, '-3 hours') to
// every row (localDayExpr) measured slower on the same scan.
const localDayCaseExpr = "case when substr(occurred_at, 12, 2) < '03' then date(substr(occurred_at, 1, 10), '-1 day') else substr(occurred_at, 1, 10) end as day"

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

// eventGroups reads the range grouped by link, type, and local day, so
// the totals, per-link opens, and daily series all fold from one query.
// Day-aligned ranges read from the materialized daily_event_counts table;
// sub-day ranges fall back to scanning catalog_events.
func (m Metrics) eventGroups(ctx context.Context, rng Range) ([]eventGroup, error) {
	if len(m.linkIDs) == 0 {
		return nil, nil
	}
	if !m.rawScan {
		if fromDay, endDay, ok := dayWindow(rng); ok {
			return db.Table("daily_event_counts").
				Select("catalog_link_id").
				Select("event_type").
				SelectRaw("local_day as day").
				SelectRaw("event_count as total").
				WhereEq("workspace_id", m.workspaceID).
				WhereIn("catalog_link_id", m.linkIDs).
				WhereIn("event_type", analyticsEventTypes).
				WhereGe("local_day", fromDay).
				WhereLt("local_day", endDay).
				WhereGt("event_count", 0).
				Get[eventGroup](ctx)
		}
	}
	return m.eventGroupsRaw(ctx, rng)
}

func (m Metrics) eventGroupsRaw(ctx context.Context, rng Range) ([]eventGroup, error) {
	return db.Table("catalog_events").
		Select("catalog_link_id").
		Select("event_type").
		SelectRaw(localDayCaseExpr).
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", analyticsEventTypes).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("catalog_link_id", "event_type", "day").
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
	if !m.rawScan {
		if fromDay, endDay, ok := dayWindow(rng); ok {
			n, err := db.Table("daily_sessions").
				WhereEq("workspace_id", m.workspaceID).
				WhereIn("catalog_link_id", m.linkIDs).
				WhereGe("local_day", fromDay).
				WhereLt("local_day", endDay).
				WhereGt("event_count", 0).
				CountDistinct(ctx, "session_hash")
			return int64(n), err
		}
	}
	n, err := m.events(rng).CountDistinct(ctx, "session_hash")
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
	var (
		rows []productViewCount
		err  error
	)
	if !m.rawScan {
		if fromDay, endDay, ok := dayWindow(rng); ok {
			rows, err = db.Table("daily_product_views").
				Select("product_id").
				SelectRaw("sum(view_count) as total").
				WhereEq("workspace_id", m.workspaceID).
				WhereIn("catalog_link_id", m.linkIDs).
				WhereGe("local_day", fromDay).
				WhereLt("local_day", endDay).
				WhereGt("view_count", 0).
				GroupBy("product_id").
				Get[productViewCount](ctx)
		} else {
			rows, err = m.productViewsRaw(ctx, rng)
		}
	} else {
		rows, err = m.productViewsRaw(ctx, rng)
	}
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		out[row.ProductID] = row.Total
	}
	return out, nil
}

func (m Metrics) productViewsRaw(ctx context.Context, rng Range) ([]productViewCount, error) {
	return db.Table("catalog_events").
		Select("product_id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereEq("event_type", string(models.EventProductView)).
		WhereNotNull("product_id").
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("product_id").
		Get[productViewCount](ctx)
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

func (m Metrics) productActivity(ctx context.Context, views, productQuotes map[int64]int64) ([]ProductActivity, error) {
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

func (m Metrics) quoteDashboardRows(ctx context.Context, rng Range) ([]models.QuoteRequest, error) {
	return m.quotesInRange(rng).
		Select("catalog_link_id", "rep_member_id", "currency", "total_cents", "status", "created_at").
		Get[models.QuoteRequest](ctx)
}

type quoteStats struct {
	Total     int64
	ByLink    map[int64]int64
	ByRep     map[int64]int64
	ByProduct map[int64]int64
	// ByDay counts quotes per calendar day in Location, bucketed while
	// the rows are in hand so the daily series needs no second scan.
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
	if !m.rawScan {
		if fromDay, endDay, ok := dayWindow(rng); ok {
			if scope := m.quoteRollupScope(ctx); scope.supported {
				return m.quoteTalliesFromRollups(ctx, fromDay, endDay, scope, includeProducts)
			}
		}
	}
	return m.quoteTalliesRaw(ctx, rng)
}

func (m Metrics) quoteTalliesFromRollups(ctx context.Context, fromDay, endDay string, scope quoteRollupScope, includeProducts bool) (quoteStats, error) {
	stats := quoteStats{
		ByLink:    map[int64]int64{},
		ByRep:     map[int64]int64{},
		ByProduct: map[int64]int64{},
		ByDay:     map[string]int64{},
	}
	type quoteRollupRow struct {
		CatalogLinkID int64
		RepMemberID   int64
		LocalDay      string
		Total         int64
	}
	q := db.Table("daily_quote_rollups").
		Select("catalog_link_id", "rep_member_id", "local_day").
		SelectRaw("sum(quote_count) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("local_day", fromDay).
		WhereLt("local_day", endDay).
		WhereGt("quote_count", 0)
	if scope.repMemberID != nil {
		q = q.WhereEq("rep_member_id", *scope.repMemberID)
	}
	rows, err := q.GroupBy("catalog_link_id", "rep_member_id", "local_day").Get[quoteRollupRow](ctx)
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
		pq := db.Table("daily_product_quotes").
			Select("product_id").
			SelectRaw("sum(quote_count) as total").
			WhereEq("workspace_id", m.workspaceID).
			WhereIn("catalog_link_id", m.linkIDs).
			WhereGe("local_day", fromDay).
			WhereLt("local_day", endDay).
			WhereGt("quote_count", 0)
		if scope.repMemberID != nil {
			pq = pq.WhereEq("rep_member_id", *scope.repMemberID)
		}
		prodRows, err := pq.GroupBy("product_id").Get[productQuoteRow](ctx)
		if err != nil {
			return quoteStats{}, err
		}
		for _, row := range prodRows {
			stats.ByProduct[row.ProductID] = row.Total
		}
	}
	return stats, nil
}

func (m Metrics) quoteTalliesRaw(ctx context.Context, rng Range) (quoteStats, error) {
	stats := quoteStats{
		ByLink:    map[int64]int64{},
		ByRep:     map[int64]int64{},
		ByProduct: map[int64]int64{},
		ByDay:     map[string]int64{},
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
		CreatedAt     time.Time
		ItemsJSON     string `db:"items_json"`
	}
	type quoteItemRef struct {
		ProductID int64 `json:"product_id"`
	}
	rows, err := m.quotesInRange(rng).
		Select("catalog_link_id", "rep_member_id", "created_at", "items_json").
		Get[quoteRow](ctx)
	if err != nil {
		return quoteStats{}, err
	}
	loc := Location()
	seen := map[int64]bool{}
	var items []quoteItemRef
	for _, row := range rows {
		stats.Total++
		stats.ByLink[row.CatalogLinkID]++
		stats.ByRep[row.RepMemberID]++
		stats.ByDay[row.CreatedAt.In(loc).Format(time.DateOnly)]++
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

func (m Metrics) recent(ctx context.Context, rng Range, limit int) ([]models.CatalogEvent, error) {
	return m.events(rng).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		With("catalog_link", "product").
		OrderByDesc("occurred_at").OrderByDesc("id").
		Limit(limit).Get(ctx)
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
	var (
		rows []dayCount
		err  error
	)
	if !m.rawScan && from.Equal(DayStart(from)) {
		loc := Location()
		fromDay := from.In(loc).Format(time.DateOnly)
		endDay := from.AddDate(0, 0, 7*weeks).In(loc).Format(time.DateOnly)
		rows, err = db.Table("daily_event_counts").
			Select("event_type").
			SelectRaw("local_day as day").
			SelectRaw("sum(event_count) as total").
			WhereEq("workspace_id", m.workspaceID).
			WhereIn("catalog_link_id", m.linkIDs).
			WhereIn("event_type", []string{
				string(models.EventLinkOpen), string(models.EventProductView),
			}).
			WhereGe("local_day", fromDay).
			WhereLt("local_day", endDay).
			WhereGt("event_count", 0).
			GroupBy("event_type", "local_day").
			Get[dayCount](ctx)
	} else {
		rows, err = db.Table("catalog_events").
			Select("event_type").
			SelectRaw(localDayCaseExpr).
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
	}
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

// Analytics computes the analytics report for rng over the scoped links
// (the same link set this Metrics was built with, loaded for their
// titles and creators). The reads are independent aggregates over the
// same range, so they run concurrently: one grouped event scan feeds
// the totals, per-link opens, and series event buckets, distinct
// sessions run beside it (grouped counts cannot fold them), and the
// quote tallies bucket their own rows by day for the series. Errors
// still surface in a fixed precedence (members, counts, quotes,
// recent, products). Product activity needs the quote tallies'
// per-product counts, so for admins its lookup starts as soon as those
// land, with the per-product views already scanned in parallel. Links
// with no opens and no quotes never appear in ByLink.
func (m Metrics) Analytics(ctx context.Context, rng Range, links []models.CatalogLink, admin bool) (AnalyticsReport, error) {
	series, seriesIndex := dailySkeleton(rng)

	var wg sync.WaitGroup
	var members []models.WorkspaceMember
	var membersErr error
	var tallied counts
	var opensByLink map[int64]int64
	var scanErr error
	var sessionCount int64
	var sessionsErr error
	var tallies quoteStats
	var quotesErr error
	var recentRows []models.CatalogEvent
	var recentErr error
	var views map[int64]int64
	var viewsErr error
	var activity []ProductActivity
	var activityErr error
	quotesDone := make(chan struct{})
	viewsDone := make(chan struct{})

	wg.Add(5)
	go func() {
		defer wg.Done()
		members, membersErr = m.members(ctx)
	}()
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

func (m Metrics) quoteDashboardRollups(ctx context.Context, fromDay, endDay string, scope quoteRollupScope) ([]dailyQuoteRow, error) {
	if len(m.linkIDs) == 0 {
		return nil, nil
	}
	q := db.Table("daily_quote_rollups").
		Select("catalog_link_id", "rep_member_id", "local_day", "currency", "status", "quote_count", "priced_quote_count", "total_cents").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereGe("local_day", fromDay).
		WhereLt("local_day", endDay).
		WhereGt("quote_count", 0)
	if scope.repMemberID != nil {
		q = q.WhereEq("rep_member_id", *scope.repMemberID)
	}
	return q.Get[dailyQuoteRow](ctx)
}

// Dashboard computes the home rollup as of now in currency over the
// loaded links, whose titles and creators name the breakdown rows.
// The four underlying reads are independent, so they run concurrently
// with fixed error precedence (quotes, current sessions, previous
// sessions, weekly events).
func (m Metrics) Dashboard(ctx context.Context, now time.Time, currency models.Currency, links []models.CatalogLink) (Dashboard, error) {
	windows := dashboardWindowsFor(now)
	quoteStart := earliestTime(windows.previousSeriesStart, windows.activityStart)
	useQuoteRollups := !m.rawScan
	var scope quoteRollupScope
	if useQuoteRollups {
		scope = m.quoteRollupScope(ctx)
		useQuoteRollups = scope.supported
	}

	var (
		wg                sync.WaitGroup
		rawQuotes         []models.QuoteRequest
		rollupQuotes      []dailyQuoteRow
		quotesErr         error
		sessionsNow       int64
		sessionsNowErr    error
		sessionsBefore    int64
		sessionsBeforeErr error
		weekEvents        []weekActivity
		weekEventsErr     error
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		if useQuoteRollups {
			loc := Location()
			fromDay := quoteStart.In(loc).Format(time.DateOnly)
			endDay := windows.tomorrow.In(loc).Format(time.DateOnly)
			rollupQuotes, quotesErr = m.quoteDashboardRollups(db.Concurrent(ctx), fromDay, endDay, scope)
			return
		}
		rawQuotes, quotesErr = m.quoteDashboardRows(db.Concurrent(ctx), Range{Start: quoteStart, End: windows.tomorrow})
	}()
	go func() {
		defer wg.Done()
		sessionsNow, sessionsNowErr = m.sessions(db.Concurrent(ctx), Range{Start: windows.weekAgo, End: windows.tomorrow})
	}()
	go func() {
		defer wg.Done()
		sessionsBefore, sessionsBeforeErr = m.sessions(db.Concurrent(ctx), Range{Start: windows.twoWeeksAgo, End: windows.weekAgo})
	}()
	go func() {
		defer wg.Done()
		weekEvents, weekEventsErr = m.weeklyEvents(db.Concurrent(ctx), windows.activityStart, dashboardActivityWeeks)
	}()
	wg.Wait()

	for _, err := range []error{quotesErr, sessionsNowErr, sessionsBeforeErr, weekEventsErr} {
		if err != nil {
			return Dashboard{}, err
		}
	}

	repNames, linkNames := dashboardNames(links)
	if useQuoteRollups {
		return rollupDashboardFromDaily(rollupQuotes, weekEvents, sessionsNow, sessionsBefore, currency, repNames, linkNames, windows), nil
	}
	return rollupDashboard(rawQuotes, weekEvents, sessionsNow, sessionsBefore, currency, repNames, linkNames, windows), nil
}

func rollupDashboardFromDaily(rows []dailyQuoteRow, weekEvents []weekActivity, sessionsNow, sessionsBefore int64, currency models.Currency, repNames, linkNames map[int64]string, windows dashboardWindows) Dashboard {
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
