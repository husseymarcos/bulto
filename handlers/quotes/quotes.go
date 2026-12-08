package quotes

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

var statuses = []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}

type inboxFilters struct {
	Status models.QuoteStatus `json:"status"`
}

func (f *inboxFilters) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.In(statuses...)))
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
	workspace, member, err := admin.MemberWorkspace(r)
	if err != nil {
		return web.Fail(err)
	}
	var filters inboxFilters
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}
	query := models.QuoteRequestsVisibleTo(member)(model.Query[models.QuoteRequest]())
	if filters.Status != "" {
		query = query.WhereEq("status", filters.Status)
	}
	quotes, err := query.With("catalog_link", "rep_member.user").
		OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Quotes", inertia.Props{
		"workspace": workspace, "member_role": member.Role, "quotes": quotes, "filter": filters.Status,
	})
}

func Update(r *web.Request) *web.Response {
	workspace, _, err := admin.MemberWorkspace(r)
	if err != nil {
		return web.Fail(err)
	}
	quote, err := admin.Scoped[models.QuoteRequest](workspace).FromRoute(r, "quote")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdateQuoteRequest(&quote)); err != nil {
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
