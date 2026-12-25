package quotes

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
	"app/quoteinbox"
)

type inboxFilters struct {
	Status models.QuoteStatus `json:"status"`
}

func (f *inboxFilters) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.In(quoteinbox.Statuses...)))
}

type statusForm struct {
	Status models.QuoteStatus `json:"status"`
}

func (f *statusForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Status, rule.Required, rule.In(quoteinbox.Statuses...)))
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
	inbox := quoteinbox.For(access.Member)
	counts, err := inbox.Counts(r)
	if err != nil {
		return web.Fail(err)
	}
	quotes, err := inbox.Page(r, filters.Status, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Quotes", inertia.Props{
		"workspace": workspace, "quotes": quotes, "filter": filters.Status, "counts": counts,
		"new_quotes": counts.New,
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
