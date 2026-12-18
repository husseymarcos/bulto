package quotes

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/internal/phone"
	"app/models"
)

var statuses = []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}

type inboxFilters struct {
	Status models.QuoteStatus `json:"status"`
}

func (f *inboxFilters) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.In(statuses...)))
}

// statusCounts tallies the visible quotes per status for the filter tabs.
// All is the sum of the three, so the tabs always add up.
type statusCounts struct {
	All       int `json:"all"`
	New       int `json:"new"`
	Contacted int `json:"contacted"`
	Closed    int `json:"closed"`
}

// quoteRow is one inbox row: the stored quote plus the buyer's display
// phone and wa.me link, resolved on the server so the page never
// rebuilds them from the stored digits. Legacy rows stored raw are
// parsed here with a digits fallback (phone.DisplayAndURL).
type quoteRow struct {
	models.QuoteRequest
	BuyerPhoneDisplay string `json:"buyer_phone_display"`
	BuyerWhatsAppURL  string `json:"buyer_whatsapp_url"`
}

type statusForm struct {
	Status models.QuoteStatus `json:"status"`
}

func (f *statusForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.Required, rule.In(statuses...)))
}

// Index is the quote inbox: admins see every quote in the workspace, reps
// only the quotes that came in through their own links.
func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	var filters inboxFilters
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}
	// Counts cover every visible quote, so the tabs keep their totals
	// while one status is filtered.
	counts := statusCounts{}
	for _, status := range statuses {
		n, err := access.Quotes().WhereEq("status", status).Count(r)
		if err != nil {
			return web.Fail(err)
		}
		counts.All += n
		switch status {
		case models.QuoteNew:
			counts.New = n
		case models.QuoteContacted:
			counts.Contacted = n
		case models.QuoteClosed:
			counts.Closed = n
		}
	}
	query := access.Quotes()
	if filters.Status != "" {
		query = query.WhereEq("status", filters.Status)
	}
	quotes, err := query.With("catalog_link", "rep_member.user").
		OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	rows := quotes.Map(func(quote models.QuoteRequest) quoteRow {
		display, link := phone.DisplayAndURL(quote.BuyerPhone)
		return quoteRow{QuoteRequest: quote, BuyerPhoneDisplay: display, BuyerWhatsAppURL: link}
	})
	return inertia.Render("Admin/Quotes", inertia.Props{
		"workspace": workspace, "quotes": rows, "filter": filters.Status, "counts": counts,
	})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	quote, err := access.QuoteFromRoute(r, "quote")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[statusForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &quote, db.Values{"status": form.Status}); err != nil {
		return web.Fail(err)
	}
	return web.Back().With("status", "Pedido actualizado.")
}
