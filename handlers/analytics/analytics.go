package analytics

import (
	"sort"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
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

type totals struct {
	Opens        int64 `json:"opens"`
	ProductViews int64 `json:"product_views"`
	AddToCart    int64 `json:"add_to_cart"`
	Searches     int64 `json:"searches"`
	Quotes       int64 `json:"quotes"`
	Sessions     int64 `json:"sessions"`
}

// dailyPoint is one calendar day of the trend series the charts plot:
// zero-filled days keep the x axis continuous over quiet stretches.
type dailyPoint struct {
	Date         string `json:"date"`
	Opens        int64  `json:"opens"`
	ProductViews int64  `json:"product_views"`
	AddToCart    int64  `json:"add_to_cart"`
	Searches     int64  `json:"searches"`
	Quotes       int64  `json:"quotes"`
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
		return web.Fail(err)
	}
	links, err := access.Links().OrderBy("title").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	linkIDs, scopedLinks := scopeLinks(links, f.LinkID)

	members, err := admin.Scoped[models.WorkspaceMember](access).With("user").Get(r)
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

	metrics := intent.NewMetrics(workspace.ID, linkIDs, access.Quotes)
	counts, opensByLink, err := metrics.CountsAndOpensByLink(r, rng)
	if err != nil {
		return web.Fail(err)
	}
	quoteStats, err := metrics.Quotes(r, rng)
	if err != nil {
		return web.Fail(err)
	}
	seriesRows, err := metrics.DailySeries(r, rng)
	if err != nil {
		return web.Fail(err)
	}
	series := make([]dailyPoint, 0, len(seriesRows))
	for _, row := range seriesRows {
		series = append(series, dailyPoint{
			Date: row.Date, Opens: row.Opens, ProductViews: row.ProductViews,
			AddToCart: row.AddToCart, Searches: row.Searches, Quotes: row.Quotes,
		})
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

	recentRows, err := metrics.Recent(r, rng, 20)
	if err != nil {
		return web.Fail(err)
	}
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
		"totals": totals{
			Opens: counts.Opens, ProductViews: counts.ProductViews, AddToCart: counts.AddToCart,
			Searches: counts.Searches, Quotes: quoteStats.Total, Sessions: counts.Sessions,
		},
		"series":  series,
		"by_link": byLink,
		"recent":  recent,
	}

	if access.IsAdmin() {
		activity, err := metrics.ProductActivity(r, rng, quoteStats.ByProduct)
		if err != nil {
			return web.Fail(err)
		}
		top := []productStat{}
		zeroQuote := []productStat{}
		for _, row := range activity {
			stat := productStat{
				ProductID: row.ProductID, SKU: row.SKU, Name: row.Name,
				StockStatus: row.StockStatus, Views: row.Views, Quotes: row.Quotes,
			}
			if stat.Views > 0 && len(top) < 10 {
				top = append(top, stat)
			}
			if stat.Views >= zeroQuoteMinViews && stat.Quotes == 0 && len(zeroQuote) < 10 {
				zeroQuote = append(zeroQuote, stat)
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
