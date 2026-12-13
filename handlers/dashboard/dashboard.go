package dashboard

import (
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/intent"
)

// Show is a workspace's home: the last week against the one before, quoted
// value over the last 30 days, and where quotes stand. Reps see the same page
// computed over their own links and quotes only.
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
	linkIDs := make([]int64, 0, len(links))
	for _, link := range links {
		linkIDs = append(linkIDs, link.ID)
	}

	metrics := intent.NewMetrics(workspace.ID, linkIDs, access.Quotes)
	dash, err := metrics.Dashboard(r, time.Now(), workspace.DefaultCurrency, links)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Dashboard", inertia.Props{
		"workspace": workspace,
		"kpis":      dash.KPIs,
		"revenue":   dash.Revenue,
		"statuses":  dash.Statuses,
		"by_rep":    dash.ByRep,
		"by_link":   dash.ByLink,
		"activity":  dash.Activity,
	})
}
