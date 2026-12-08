package categories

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
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	categories, err := admin.Scoped[models.Category](workspace).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": categories})
}

func Edit(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	category, err := admin.Scoped[models.Category](workspace).FromRoute(r, "category")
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
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		category, err := admin.Scoped[models.Category](workspace).FromRoute(r, "category")
		if err != nil {
			return err
		}
		if err := auth.Authorize(r, models.DeleteCategory(&category)); err != nil {
			return err
		}
		inUse, err := admin.Scoped[models.Product](workspace).WhereEq("category_id", category.ID).Exists(r)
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
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		category := models.Category{WorkspaceID: workspace.ID}
		ability := models.CreateCategory(&workspace)
		if !creating {
			existing, err := admin.Scoped[models.Category](workspace).FromRoute(r, "category")
			if err != nil {
				return err
			}
			category = existing
			ability = models.UpdateCategory(&category)
		}
		if err := auth.Authorize(r, ability); err != nil {
			return err
		}
		form, err := r.Validate[categoryForm]()
		if err != nil {
			return err
		}
		exists, err := admin.Scoped[models.Category](workspace).WhereEq("slug", form.Slug).WhereNe("id", category.ID).Exists(r)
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
