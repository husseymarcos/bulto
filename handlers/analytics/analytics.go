package analytics

import (
	"sort"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

// zeroQuoteMinViews is the view count at which a product with no quotes in
// range becomes a pricing or stock signal worth surfacing to admins.
const zeroQuoteMinViews = 5

const maxRangeDays = 366

// rangeTimeZone is the calendar timezone for dashboard date ranges. The
// page presets and timestamps use the same zone, so a day on screen is
// the day the server filters. Stored timestamps remain UTC.
const rangeTimeZone = "America/Argentina/Buenos_Aires"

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

type dateRange struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Start time.Time `json:"-"`
	End   time.Time `json:"-"` // exclusive
}

type totals struct {
	Opens        int64 `json:"opens"`
	ProductViews int64 `json:"product_views"`
	Searches     int64 `json:"searches"`
	Quotes       int64 `json:"quotes"`
	Sessions     int64 `json:"sessions"`
}

type productStat struct {
	ProductID   int64  `json:"product_id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	StockStatus string `json:"stock_status"`
	Views       int64  `json:"views"`
	Quotes      int64  `json:"quotes"`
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
	workspace, member, err := admin.MemberWorkspace(r)
	if err != nil {
		return web.Fail(err)
	}
	var f filters
	if err := r.QueryInto(&f); err != nil {
		return web.Fail(err)
	}
	rng, err := parseRange(f)
	if err != nil {
		return web.Fail(err)
	}
	links, err := models.CatalogLinksVisibleTo(member)(model.Query[models.CatalogLink]()).
		OrderBy("title").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	linkIDs, scopedLinks := scopeLinks(links, f.LinkID)

	members, err := admin.Scoped[models.WorkspaceMember](workspace).With("user").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	memberNames := map[int64]string{}
	for _, m := range members {
		name := ""
		if m.User != nil {
			name = m.User.Name
		}
		memberNames[m.ID] = name
	}

	base := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", workspace.ID).
		WhereIn("catalog_link_id", linkIDs).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End)

	countOf := func(eventType models.EventType) (int64, error) {
		n, err := base.WhereEq("event_type", eventType).Count(r)
		return int64(n), err
	}
	openCount, err := countOf(models.EventLinkOpen)
	if err != nil {
		return web.Fail(err)
	}
	viewCount, err := countOf(models.EventProductView)
	if err != nil {
		return web.Fail(err)
	}
	searchCount, err := countOf(models.EventSearch)
	if err != nil {
		return web.Fail(err)
	}
	sessionCount, err := base.CountDistinct(r, "session_hash")
	if err != nil {
		return web.Fail(err)
	}

	opensByLink, err := opensByLink(r, workspace.ID, linkIDs, rng)
	if err != nil {
		return web.Fail(err)
	}
	// Quotes come from the saved requests, and per-product quotes from
	// each quote's item snapshot counted once per product. Unlike
	// quote_submit events, snapshots exist for orders placed before
	// event tracking shipped, so they cannot invent zero-quote signals.
	quoteRows, err := model.Query[models.QuoteRequest]().
		WhereEq("workspace_id", workspace.ID).
		WhereIn("catalog_link_id", linkIDs).
		WhereGe("created_at", rng.Start).
		WhereLt("created_at", rng.End).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	quotesByLink := map[int64]int64{}
	quotesByRep := map[int64]int64{}
	productQuotes := map[int64]int64{}
	for _, quote := range quoteRows {
		quotesByLink[quote.CatalogLinkID]++
		quotesByRep[quote.RepMemberID]++
		seen := map[int64]bool{}
		for _, item := range quote.Items.V {
			if !seen[item.ProductID] {
				seen[item.ProductID] = true
				productQuotes[item.ProductID]++
			}
		}
	}
	quoteTotal := int64(len(quoteRows))

	byLink := make([]linkStat, 0, len(scopedLinks))
	opensByRep := map[int64]int64{}
	for _, link := range scopedLinks {
		opensByRep[link.CreatedByMemberID] += opensByLink[link.ID]
		if opensByLink[link.ID] == 0 && quotesByLink[link.ID] == 0 {
			continue
		}
		byLink = append(byLink, linkStat{
			LinkID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel,
			RepMemberID: link.CreatedByMemberID, RepName: memberNames[link.CreatedByMemberID],
			Opens: opensByLink[link.ID], Quotes: quotesByLink[link.ID],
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

	recent, err := recentActivity(r, base)
	if err != nil {
		return web.Fail(err)
	}

	options := make([]linkOption, 0, len(links))
	for _, link := range links {
		options = append(options, linkOption{ID: link.ID, Title: link.Title, ClientLabel: link.ClientLabel})
	}

	props := inertia.Props{
		"workspace":   workspace,
		"member_role": member.Role,
		"range":       rng,
		"link_id":     f.LinkID,
		"links":       options,
		"totals": totals{
			Opens: openCount, ProductViews: viewCount, Searches: searchCount,
			Quotes: quoteTotal, Sessions: int64(sessionCount),
		},
		"by_link": byLink,
		"recent":  recent,
	}

	if member.IsAdmin() {
		stats, err := productStats(r, workspace.ID, linkIDs, rng, productQuotes)
		if err != nil {
			return web.Fail(err)
		}
		props["top_products"] = stats.top
		props["zero_quote_products"] = stats.zeroQuote
		props["by_rep"] = repActivity(opensByRep, quotesByRep, memberNames)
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

func parseRange(f filters) (dateRange, error) {
	loc := Location()
	now := time.Now().In(loc)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if strings.TrimSpace(f.To) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(f.To), loc)
		if err != nil {
			return dateRange{}, admin.Invalid("to", "Usá el formato AAAA-MM-DD.")
		}
		to = parsed
	}
	from := to.AddDate(0, 0, -29)
	if strings.TrimSpace(f.From) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(f.From), loc)
		if err != nil {
			return dateRange{}, admin.Invalid("from", "Usá el formato AAAA-MM-DD.")
		}
		from = parsed
	}
	if from.After(to) {
		return dateRange{}, admin.Invalid("from", "La fecha inicial debe ser igual o anterior a la final.")
	}
	if to.Sub(from) > maxRangeDays*24*time.Hour {
		return dateRange{}, admin.Invalid("from", "El rango máximo es de 366 días.")
	}
	return dateRange{
		From: from.Format("2006-01-02"), To: to.Format("2006-01-02"),
		Start: from, End: to.AddDate(0, 0, 1),
	}, nil
}

type groupedCount struct {
	ID    int64
	Total int64
}

func opensByLink(r *web.Request, workspaceID int64, linkIDs []int64, rng dateRange) (map[int64]int64, error) {
	rows, err := db.Table("catalog_events").
		SelectRaw("catalog_link_id as id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", workspaceID).
		WhereIn("catalog_link_id", linkIDs).
		WhereEq("event_type", string(models.EventLinkOpen)).
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("catalog_link_id").
		Get[groupedCount](r)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, row := range rows {
		out[row.ID] = row.Total
	}
	return out, nil
}

type productCounts struct {
	top       []productStat
	zeroQuote []productStat
}

func productStats(r *web.Request, workspaceID int64, linkIDs []int64, rng dateRange, productQuotes map[int64]int64) (productCounts, error) {
	out := productCounts{top: []productStat{}, zeroQuote: []productStat{}}
	type viewCount struct {
		ProductID int64
		Total     int64
	}
	rows, err := db.Table("catalog_events").
		Select("product_id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", workspaceID).
		WhereIn("catalog_link_id", linkIDs).
		WhereEq("event_type", string(models.EventProductView)).
		WhereNotNull("product_id").
		WhereGe("occurred_at", rng.Start).
		WhereLt("occurred_at", rng.End).
		GroupBy("product_id").
		Get[viewCount](r)
	if err != nil {
		return out, err
	}
	views := map[int64]int64{}
	ids := []int64{}
	seen := map[int64]bool{}
	for _, row := range rows {
		views[row.ProductID] = row.Total
		if !seen[row.ProductID] {
			seen[row.ProductID] = true
			ids = append(ids, row.ProductID)
		}
	}
	for id := range productQuotes {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	products, err := model.Query[models.Product]().
		WhereEq("workspace_id", workspaceID).WhereIn("id", ids).Get(r)
	if err != nil {
		return out, err
	}
	byID := map[int64]models.Product{}
	for _, product := range products {
		byID[product.ID] = product
	}
	stats := make([]productStat, 0, len(ids))
	for _, id := range ids {
		product, found := byID[id]
		if !found {
			continue
		}
		stats = append(stats, productStat{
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
	for _, stat := range stats {
		if stat.Views > 0 && len(out.top) < 10 {
			out.top = append(out.top, stat)
		}
		if stat.Views >= zeroQuoteMinViews && stat.Quotes == 0 && len(out.zeroQuote) < 10 {
			out.zeroQuote = append(out.zeroQuote, stat)
		}
	}
	return out, nil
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

func recentActivity(r *web.Request, base *model.Builder[models.CatalogEvent]) ([]recentEvent, error) {
	// Opens and product views only: one quote_submit row per quoted
	// product would let a single order crowd every follow-up signal out
	// of the feed.
	rows, err := base.
		WhereIn("event_type", []string{
			string(models.EventLinkOpen), string(models.EventProductView),
		}).
		With("catalog_link", "product").
		OrderByDesc("occurred_at").OrderByDesc("id").
		Limit(20).Get(r)
	if err != nil {
		return nil, err
	}
	out := make([]recentEvent, 0, len(rows))
	for _, row := range rows {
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
		out = append(out, item)
	}
	return out, nil
}
