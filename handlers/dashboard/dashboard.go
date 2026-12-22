package dashboard

import (
	"cmp"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/intent"
	"app/internal/phone"
	"app/models"
	"app/partnerinvite"
)

// Show is a workspace's home: the last week against the one before, quoted
// value over the last 30 days, and where quotes stand. Reps see the same page
// computed over their own links and quotes only, plus the selling shortcuts
// their home opens with.
func Show(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace

	links, err := access.Links().With("created_by_member.user").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	dash, err := intent.NewMetrics(access.Member, links).Dashboard(r, time.Now(), workspace.DefaultCurrency)
	if err != nil {
		return web.Fail(err)
	}

	inviteToLiquida, err := partnerinvite.Show(r, access.Member)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{
		"workspace":         workspace,
		"kpis":              dash.KPIs,
		"revenue":           dash.Revenue,
		"statuses":          dash.Statuses,
		"by_rep":            dash.ByRep,
		"by_link":           dash.ByLink,
		"activity":          dash.Activity,
		"invite_to_liquida": inviteToLiquida,
	}
	if !access.IsAdmin() {
		props["selling"], err = sellingFor(r, access, links)
		if err != nil {
			return web.Fail(err)
		}
	}
	return inertia.Render("Admin/Dashboard", props)
}

// shortcuts caps how many links and new quotes a rep's home lists.
const shortcuts = 3

// selling is what a rep acts on first: links to share and quotes nobody
// has answered yet.
type selling struct {
	Links          []shareLink `json:"links"`
	NewQuotes      []newQuote  `json:"new_quotes"`
	NewQuotesTotal int         `json:"new_quotes_total"`
}

type shareLink struct {
	ID          int64   `json:"id"`
	Token       string  `json:"token"`
	Title       string  `json:"title"`
	ClientLabel *string `json:"client_label"`
}

type newQuote struct {
	ID               int64           `json:"id"`
	BuyerLabel       string          `json:"buyer_label"`
	BuyerWhatsAppURL string          `json:"buyer_whatsapp_url"`
	LinkTitle        string          `json:"link_title"`
	Currency         models.Currency `json:"currency"`
	TotalCents       int64           `json:"total_cents"`
	PricesHidden     bool            `json:"prices_hidden"`
	CreatedAt        time.Time       `json:"created_at"`
}

func sellingFor(r *web.Request, access admin.Access, links []models.CatalogLink) (selling, error) {
	out := selling{Links: []shareLink{}, NewQuotes: []newQuote{}}

	now := time.Now()
	byID := make(map[int64]models.CatalogLink, len(links))
	open := make([]models.CatalogLink, 0, len(links))
	for _, link := range links {
		byID[link.ID] = link
		if link.AvailableAt(now) {
			open = append(open, link)
		}
	}
	slices.SortFunc(open, func(a, b models.CatalogLink) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	for _, link := range open[:min(len(open), shortcuts)] {
		out.Links = append(out.Links, shareLink{
			ID: link.ID, Token: link.Token, Title: link.Title, ClientLabel: link.ClientLabel,
		})
	}

	var err error
	out.NewQuotesTotal, err = access.Quotes().WhereEq("status", models.QuoteNew).Count(r)
	if err != nil {
		return selling{}, err
	}
	quotes, err := access.Quotes().WhereEq("status", models.QuoteNew).
		OrderByDesc("created_at").OrderByDesc("id").Limit(shortcuts).Get(r)
	if err != nil {
		return selling{}, err
	}
	for _, quote := range quotes {
		link := byID[quote.CatalogLinkID]
		_, whatsapp := phone.DisplayAndURL(quote.BuyerPhone)
		out.NewQuotes = append(out.NewQuotes, newQuote{
			ID: quote.ID, BuyerLabel: quote.BuyerLabel(link.ClientLabel), BuyerWhatsAppURL: whatsapp,
			LinkTitle: link.Title, Currency: quote.Currency, TotalCents: quote.TotalCents,
			PricesHidden: slices.ContainsFunc(quote.Items.V, func(item models.QuoteItem) bool { return item.PricesHidden }),
			CreatedAt:    quote.CreatedAt,
		})
	}
	return out, nil
}
