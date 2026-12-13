package intent

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/models"
)

const maxRangeDays = 366

// rangeTimeZone is the calendar timezone for dashboard date ranges. The
// page presets and timestamps use the same zone, so a day on screen is
// the day the server filters. Stored timestamps remain UTC.
const rangeTimeZone = "America/Argentina/Buenos_Aires"

// Location is the calendar timezone dashboards bucket days in.
func Location() *time.Location {
	if loc, err := time.LoadLocation(rangeTimeZone); err == nil {
		return loc
	}
	// Argentina has kept UTC-3 year-round since 2009, and ranges span at
	// most 366 days, so the fixed offset is exact where it matters when
	// the host has no zoneinfo database.
	return time.FixedZone(rangeTimeZone, -3*60*60)
}

// DayStart is the start of the calendar day containing t in Location.
func DayStart(t time.Time) time.Time {
	local := t.In(Location())
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, Location())
}

// Range is a calendar date range: From and To are the YYYY-MM-DD days
// shown to the user, Start and End the matching instants as [Start, End).
type Range struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Start time.Time `json:"-"`
	End   time.Time `json:"-"` // exclusive
}

// ParseRange resolves from and to query dates against now. Either date
// may be blank: to defaults to today and from to 29 days before it.
func ParseRange(from, to string, now time.Time) (Range, error) {
	loc := Location()
	toDay := DayStart(now)
	if strings.TrimSpace(to) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(to), loc)
		if err != nil {
			return Range{}, invalid("to", "Usá el formato AAAA-MM-DD.")
		}
		toDay = parsed
	}
	fromDay := toDay.AddDate(0, 0, -29)
	if strings.TrimSpace(from) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(from), loc)
		if err != nil {
			return Range{}, invalid("from", "Usá el formato AAAA-MM-DD.")
		}
		fromDay = parsed
	}
	if fromDay.After(toDay) {
		return Range{}, invalid("from", "La fecha inicial debe ser igual o anterior a la final.")
	}
	if toDay.Sub(fromDay) > maxRangeDays*24*time.Hour {
		return Range{}, invalid("from", "El rango máximo es de 366 días.")
	}
	return Range{
		From: fromDay.Format("2006-01-02"), To: toDay.Format("2006-01-02"),
		Start: fromDay, End: toDay.AddDate(0, 0, 1),
	}, nil
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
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
	Opens        int64
	ProductViews int64
	AddToCart    int64
	Searches     int64
	Sessions     int64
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
	ProductID   int64
	SKU         string
	Name        string
	StockStatus string
	Views       int64
	Quotes      int64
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
		SelectRaw("date(occurred_at, '-3 hours') as day").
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
	Date         string
	Opens        int64
	ProductViews int64
	AddToCart    int64
	Searches     int64
	Quotes       int64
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
		SelectRaw("date(occurred_at, '-3 hours') as day").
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
