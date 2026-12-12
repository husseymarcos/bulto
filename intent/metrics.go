package intent

import (
	"context"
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
	Searches     int64
	Sessions     int64
}

func (m Metrics) Counts(ctx context.Context, rng Range) (Counts, error) {
	type eventCount struct {
		EventType string
		Total     int64
	}
	rows, err := db.Table("catalog_events").
		Select("event_type").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView), string(models.EventSearch),
		}).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("event_type").
		Get[eventCount](ctx)
	if err != nil {
		return Counts{}, err
	}
	var counts Counts
	for _, row := range rows {
		switch models.EventType(row.EventType) {
		case models.EventLinkOpen:
			counts.Opens = row.Total
		case models.EventProductView:
			counts.ProductViews = row.Total
		case models.EventSearch:
			counts.Searches = row.Total
		}
	}
	counts.Sessions, err = m.Sessions(ctx, rng)
	if err != nil {
		return Counts{}, err
	}
	return counts, nil
}

// Sessions counts distinct buyer session hashes in a range.
func (m Metrics) Sessions(ctx context.Context, rng Range) (int64, error) {
	n, err := m.events(rng).CountDistinct(ctx, "session_hash")
	return int64(n), err
}

// OpensByLink counts link_open events per link in a range.
func (m Metrics) OpensByLink(ctx context.Context, rng Range) (map[int64]int64, error) {
	type groupedCount struct {
		ID    int64
		Total int64
	}
	rows, err := db.Table("catalog_events").
		SelectRaw("catalog_link_id as id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", m.workspaceID).
		WhereIn("catalog_link_id", m.linkIDs).
		WhereEq("event_type", string(models.EventLinkOpen)).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("catalog_link_id").
		Get[groupedCount](ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		out[row.ID] = row.Total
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
	products, err := model.Query[models.Product]().
		WhereEq("workspace_id", m.workspaceID).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]models.Product{}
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
			StockStatus: string(product.StockStatus), Views: views[id], Quotes: productQuotes[id],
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
	rows, err := m.QuoteRows(ctx, rng)
	if err != nil {
		return QuoteStats{}, err
	}
	stats := QuoteStats{
		Total:     int64(len(rows)),
		ByLink:    map[int64]int64{},
		ByRep:     map[int64]int64{},
		ByProduct: map[int64]int64{},
	}
	for _, quote := range rows {
		stats.ByLink[quote.CatalogLinkID]++
		stats.ByRep[quote.RepMemberID]++
		seen := map[int64]bool{}
		for _, item := range quote.Items.V {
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
