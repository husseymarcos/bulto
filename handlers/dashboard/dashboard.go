package dashboard

import (
	"cmp"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/intent"
	"app/models"
	"app/partnerinvite"
	"app/quoteinbox"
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

	linksQuery := access.Links()
	if access.IsAdmin() {
		linksQuery = linksQuery.With("created_by_member.user")
	}
	links, err := linksQuery.Get(r)
	if err != nil {
		return web.Fail(err)
	}

	metrics := intent.NewMetrics(access.Member, links)
	if access.IsAdmin() {
		metrics = metrics.AllWorkspaceLinks()
	}
	dash, err := metrics.Dashboard(r, time.Now(), workspace.DefaultCurrency)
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
	Links     []shareLink `json:"links"`
	NewQuotes []newQuote  `json:"new_quotes"`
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
	Priced           bool            `json:"priced"`
	CreatedAt        time.Time       `json:"created_at"`
}

func sellingFor(r *web.Request, access admin.Access, links []models.CatalogLink) (selling, error) {
	out := selling{Links: []shareLink{}, NewQuotes: []newQuote{}}

	now := time.Now()
	open := make([]models.CatalogLink, 0, len(links))
	for _, link := range links {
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

	quotes, err := quoteinbox.For(access.Member).LatestUnansweredForLinks(r, shortcuts, links)
	if err != nil {
		return selling{}, err
	}
	linkTitles := make(map[int64]string, len(links))
	for _, link := range links {
		linkTitles[link.ID] = link.Title
	}
	for _, quote := range quotes {
		out.NewQuotes = append(out.NewQuotes, newQuote{
			ID: quote.ID, BuyerLabel: quote.BuyerLabel, BuyerWhatsAppURL: quote.BuyerWhatsAppURL,
			LinkTitle: linkTitles[quote.CatalogLinkID],
			Currency:  quote.Currency, TotalCents: quote.TotalCents, Priced: quote.Priced,
			CreatedAt: quote.CreatedAt,
		})
	}
	return out, nil
}
