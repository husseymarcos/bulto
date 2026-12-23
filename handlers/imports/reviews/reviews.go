// Package reviews shows what an uploaded price list would change before it
// is imported.
package reviews

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/admin"
	"app/httperr"
	"app/internal/spreadsheet"
	"app/models"
)

type reviewForm struct {
	File        *web.Upload `json:"file"`
	PriceListID int64       `json:"price_list_id"`
}

func (f *reviewForm) Rules() validation.Rules {
	return validation.For(f,
		catalogimport.Spreadsheet(&f.File),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
	)
}

func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[reviewForm]()
	if err != nil {
		return web.Fail(err)
	}
	exists, err := admin.Scoped[models.PriceList](access).WhereEq("id", form.PriceListID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if !exists {
		return web.Fail(httperr.Invalid("price_list_id", "Elegí una lista de precios de esta empresa."))
	}
	review, err := catalogimport.Upload(r, access.Member, form.PriceListID, form.File)
	var unreadable *spreadsheet.FileError
	if errors.As(err, &unreadable) {
		return web.Fail(httperr.Invalid("file", unreadable.Message))
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.import-reviews.show", "workspace", access.Workspace.ID, "review", review.ID)
}

func Show(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	review, err := admin.ScopedRoute[models.ImportReview](access, r, "review")
	if err != nil {
		return web.Fail(err)
	}
	list, err := admin.Scoped[models.PriceList](access).WhereEq("id", review.PriceListID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	summary, err := catalogimport.Summarize(r, review)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/ImportReview", inertia.Props{
		"workspace": access.Workspace, "review": review, "list": list, "summary": summary,
	})
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	review, err := admin.ScopedRoute[models.ImportReview](access, r, "review")
	if err != nil {
		return web.Fail(err)
	}
	if err := catalogimport.Discard(r, review); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.imports.index", "workspace", access.Workspace.ID).
		With("status", "No se cambió nada.")
}
