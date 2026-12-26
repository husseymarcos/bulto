// Package clients serves the list of buyers who ordered from a workspace.
package clients

import (
	"net/url"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/clients"
	"app/handlers/admin"
)

const pageSize = 50

// MaxQuery caps what a member may type in the clients search box.
const MaxQuery = 255

type filters struct {
	Query string `json:"q"`
	Order string `json:"order"`
}

func (f *filters) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Query, rule.Max(MaxQuery)),
		rule.Field(&f.Order, rule.In("", string(clients.OrderRecent), string(clients.OrderQuiet), string(clients.OrderFrequent))),
	)
}

// Index serves one page of the workspace's clients, narrowed by the search
// box and ordered by the page's select. List folds every group first, so a
// client's orders and totals are complete on every page; only the page's
// clients ship.
func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	var filter filters
	if err := r.QueryInto(&filter); err != nil {
		return web.Fail(err)
	}
	order := clients.Order(filter.Order)
	if order == "" {
		order = clients.OrderRecent
	}
	all, err := clients.List(r, access.Workspace.ID)
	if err != nil {
		return web.Fail(err)
	}
	matched := clients.SearchClients(all, filter.Query, order)
	page := r.Page(pageSize)
	start := min(page.Offset(), len(matched))
	end := min(start+page.Size+1, len(matched))
	paginator := pagination.NewSimple(matched[start:end], page).
		Appends(url.Values{"q": {strings.TrimSpace(filter.Query)}, "order": {string(order)}})
	return inertia.Render("Admin/Clients", inertia.Props{
		"workspace":     access.Workspace,
		"clients":       paginator,
		"search":        filter.Query,
		"order":         string(order),
		"total_clients": len(all),
	})
}
