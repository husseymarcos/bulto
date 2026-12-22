package quotes

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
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

type quoteRow struct {
	models.QuoteRequest
	BuyerLabel        string `json:"buyer_label"`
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
	page := r.Page(30)
	var quotes *pagination.SimplePaginator[models.QuoteRequest]
	if filters.Status == "" && access.IsAdmin() {
		quotes, err = adminPage(r, access, page)
	} else {
		query := access.Quotes()
		if filters.Status != "" {
			query = query.WhereEq("status", filters.Status)
		}
		quotes, err = query.With("catalog_link", "rep_member.user").
			OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, page)
	}
	if err != nil {
		return web.Fail(err)
	}
	rows := quotes.Map(func(quote models.QuoteRequest) quoteRow {
		display, link := phone.DisplayAndURL(quote.BuyerPhone)
		var clientLabel *string
		if quote.CatalogLink != nil {
			clientLabel = quote.CatalogLink.ClientLabel
		}
		return quoteRow{QuoteRequest: quote, BuyerLabel: quote.BuyerLabel(clientLabel), BuyerPhoneDisplay: display, BuyerWhatsAppURL: link}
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

// adminPage loads one unfiltered inbox page for an admin. Ordering the
// whole workspace by created_at in SQL cannot use the
// (workspace_id, status, created_at) index — status is not pinned — so
// the database sorts every quote row before applying the page limit.
// Instead one UNION ALL statement walks each status through that index
// newest-first, stopping each walk after offset+page+1 rows, and the
// outer order and limit apply the page. Sharing one statement gives the
// walks one snapshot on SQLite and PostgreSQL alike, so a quote that
// changes status while the page loads can neither appear twice nor
// vanish, exactly as with the single query this replaces. The page's
// ids then eager-load with their relations and restore the statement's
// order. Filtered and rep listings keep the single-query path: the
// status filter pins the same index, and a rep's scope pins
// (workspace_id, rep_member_id, created_at) instead.
func adminPage(r *web.Request, access admin.Access, page pagination.Page) (*pagination.SimplePaginator[models.QuoteRequest], error) {
	size := max(page.Size, 1)
	bound := page.Offset() + size + 1
	var walks *db.Query
	for i, status := range statuses {
		branch := db.TableSub(
			db.Table("quote_requests").
				Select("id", "created_at").
				WhereEq("workspace_id", access.Workspace.ID).
				WhereEq("status", status).
				OrderByDesc("created_at").OrderByDesc("id").
				Limit(bound),
			"status_walk")
		if i == 0 {
			walks = branch
		} else {
			walks = walks.UnionAll(branch)
		}
	}
	type pageRow struct {
		ID        int64     `db:"id"`
		CreatedAt time.Time `db:"created_at"`
	}
	keys, err := walks.OrderByDesc("created_at").OrderByDesc("id").
		Limit(size + 1).Offset(page.Offset()).Get[pageRow](r)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return pagination.NewSimple([]models.QuoteRequest{}, page), nil
	}
	ids := make([]int64, len(keys))
	for i, key := range keys {
		ids[i] = key.ID
	}
	rows, err := access.Quotes().WhereIn("id", ids).
		With("catalog_link", "rep_member.user").Get(r)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.QuoteRequest, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]models.QuoteRequest, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	return pagination.NewSimple(ordered, page), nil
}
