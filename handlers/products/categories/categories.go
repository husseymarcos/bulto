package categories

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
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

// categoryRow is one row of the index payload: the category plus how many
// products belong to it, tallied in one grouped query for the workspace.
type categoryRow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Products int    `json:"products_count"`
}

type categoryProductCount struct {
	CategoryID int64 `db:"category_id"`
	Total      int   `db:"total"`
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
	rows := make([]categoryRow, len(categories))
	index := make(map[int64]int, len(categories))
	for i, category := range categories {
		rows[i] = categoryRow{ID: category.ID, Name: category.Name, Slug: category.Slug}
		index[category.ID] = i
	}
	if len(categories) == 0 {
		return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": rows})
	}
	counts, err := db.Table("products").
		Select("category_id").
		SelectRaw("count(*) as total").
		WhereEq("workspace_id", workspace.ID).
		WhereNotNull("category_id").
		GroupBy("category_id").
		Get[categoryProductCount](r)
	if err != nil {
		return web.Fail(err)
	}
	for _, count := range counts {
		if i, ok := index[count.CategoryID]; ok {
			rows[i].Products = count.Total
		}
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": rows})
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
		if _, err := catalogwrite.New(workspace.ID).SaveCategory(r, category, form.Name, form.Slug); err != nil {
			if errors.Is(err, catalogwrite.ErrSlugInUse) {
				return admin.Invalid("slug", "Ya existe una categoría con ese identificador.")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.categories.index", "workspace", workspace.ID).With("status", "Categoría guardada.")
}
