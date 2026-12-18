package analytics

import (
	"errors"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/intent"
	"app/models"
)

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

type linkOption struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	ClientLabel *string `json:"client_label"`
}

// Index is the buyer-intent dashboard. Admins see workspace-wide product
// signals and per-rep/per-link activity; reps only ever see aggregates
// over their own links because every query is scoped to the visible link
// set before any number is computed. The read model owns the whole
// rollup; this handler only resolves access and maps it to props.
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
		var rangeErr *intent.RangeError
		if errors.As(err, &rangeErr) {
			return web.Fail(httperr.Invalid(rangeErr.Field, rangeErr.Message))
		}
		return web.Fail(err)
	}
	links, err := access.Links().OrderBy("title").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	linkIDs, scopedLinks := scopeLinks(links, f.LinkID)

	report, err := intent.NewMetrics(workspace.ID, linkIDs, access.Quotes).
		Analytics(r, rng, scopedLinks, access.IsAdmin())
	if err != nil {
		return web.Fail(err)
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
		"totals":    report.Totals,
		"series":    report.Series,
		"by_link":   report.ByLink,
		"recent":    report.Recent,
	}
	if access.IsAdmin() {
		props["top_products"] = report.TopProducts
		props["zero_quote_products"] = report.ZeroQuoteProducts
		props["by_rep"] = report.ByRep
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
