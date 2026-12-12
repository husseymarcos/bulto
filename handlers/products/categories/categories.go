package categories

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

type categoryForm struct {
	Name string `json:"name"`
	Slug string `json:"slug" transform:"lowercase"`
}

func (f *categoryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Slug, rule.Required, rule.Max(255), rule.Regex("^[a-zA-Z0-9]+(-[a-zA-Z0-9]+)*$")),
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
	categories, err := admin.Scoped[models.Category](access).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": categories})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	category, err := admin.ScopedRoute[models.Category](access, r, "category")
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "category": category})
}

func Store(r *web.Request) *web.Response {
	return save(r, true)
}

func Update(r *web.Request) *web.Response {
	return save(r, false)
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		category, err := admin.ScopedRoute[models.Category](access, r, "category")
		if err != nil {
			return err
		}
		inUse, err := admin.Scoped[models.Product](access).WhereEq("category_id", category.ID).Exists(r)
		if err != nil {
			return err
		}
		if inUse {
			return admin.Invalid("delete", "Quitá esta categoría de sus productos antes de eliminarla.")
		}
		return model.Delete(r, &category)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.categories.index", "workspace", workspace.ID).With("status", "Categoría eliminada.")
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		category := models.Category{WorkspaceID: workspace.ID}
		if !creating {
			existing, err := admin.ScopedRoute[models.Category](access, r, "category")
			if err != nil {
				return err
			}
			category = existing
		}
		form, err := r.Validate[categoryForm]()
		if err != nil {
			return err
		}
		exists, err := admin.Scoped[models.Category](access).WhereEq("slug", form.Slug).WhereNe("id", category.ID).Exists(r)
		if err != nil {
			return err
		}
		if exists {
			return admin.Invalid("slug", "Ya existe una categoría con ese identificador.")
		}
		if creating {
			category.Name, category.Slug = form.Name, form.Slug
			return model.Create(r, &category)
		}
		return model.Update(r, &category, db.Values{"name": form.Name, "slug": form.Slug})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.categories.index", "workspace", workspace.ID).With("status", "Categoría guardada.")
}
