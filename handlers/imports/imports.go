package imports

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/admin"
	"app/httperr"
	"app/models"
)

type importForm struct {
	File        *web.Upload `json:"file"`
	PriceListID int64       `json:"price_list_id"`
}

func (f *importForm) Rules() validation.Rules {
	return validation.For(f,
		catalogimport.Spreadsheet(&f.File),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
	)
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

func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	form, err := r.Validate[importForm]()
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
	if err := catalogimport.Start(r, access.Member, form.PriceListID, form.File); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.imports.index", "workspace", workspace.ID).
		With("status", "Importación en curso: el resultado aparece en esta lista.")
}
