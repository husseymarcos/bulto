package imports

import (
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/jobs"
	"app/models"
)

type importForm struct {
	File        *web.Upload `json:"file"`
	PriceListID int64       `json:"price_list_id"`
}

func (f *importForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.File, rule.Required, rule.Mimes("csv", "xlsx"), rule.Max(10240)),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
	)
}

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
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
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	member := access.Member
	form, err := r.Validate[importForm]()
	if err != nil {
		return web.Fail(err)
	}
	exists, err := admin.Scoped[models.PriceList](access).WhereEq("id", form.PriceListID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if !exists {
		return web.Fail(admin.Invalid("price_list_id", "Elegí una lista de precios de este espacio."))
	}
	dir := fmt.Sprintf("imports/%d", workspace.ID)
	storagePath, err := form.File.Store(r, storage.From(r), dir)
	if err != nil {
		return web.Fail(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: form.PriceListID, ImportedByMemberID: member.ID,
		Filename: form.File.Name, StoragePath: storagePath, Status: models.ImportQueued,
	}
	if err := model.Create(r, &imp); err != nil {
		_ = storage.Delete(r, storagePath)
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.ImportCatalog{ImportID: imp.ID}); err != nil {
		_ = model.Update(r, &imp, db.Values{"status": models.ImportFailed})
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.imports.index", "workspace", workspace.ID).
		With("status", "Importación en curso: el resultado aparece en esta lista.")
}
