package imports

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/admin"
	"app/models"
)

type importForm struct {
	ReviewID    int64 `json:"review_id"`
	HideMissing bool  `json:"hide_missing"`
}

func (f *importForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.ReviewID, rule.Required, rule.Min(1)))
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	lists, err := admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	imports, err := admin.Scoped[models.CatalogImport](access).
		OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Import", inertia.Props{
		"workspace": workspace, "lists": lists, "imports": imports,
	})
}

// Store imports a price list the member has reviewed.
func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[importForm]()
	if err != nil {
		return web.Fail(err)
	}
	done := web.RedirectRoute("admin.imports.index", "workspace", access.Workspace.ID)
	review, err := admin.Scoped[models.ImportReview](access).WhereEq("id", form.ReviewID).First(r)
	if err == nil {
		err = catalogimport.Confirm(r, access.Member, review, form.HideMissing)
	}
	// A second tap on the button finds its import already in the history.
	if db.IsNotFound(err) || errors.Is(err, catalogimport.ErrReviewGone) {
		return done
	}
	if err != nil {
		return web.Fail(err)
	}
	return done.With("status", "Importación en curso: el resultado aparece en esta lista.")
}
