package categories

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/httperr"
	"app/models"
	"app/productimages"
)

type categoryForm struct {
	Name string `json:"name"`
	Slug string `json:"slug" transform:"lowercase"`
}

func (f *categoryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Slug, rule.Max(255), rule.Regex("^[a-zA-Z0-9]+(-[a-zA-Z0-9]+)*$")),
	)
}

// categoryRow is one card of the index payload: the category, how many
// products belong to it, and the photo of one of them as its cover (nil
// when none has a photo).
type categoryRow struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	Products int     `json:"products_count"`
	CoverURL *string `json:"cover_url"`
}

type categorySummary struct {
	CategoryID     int64  `db:"category_id"`
	Total          int    `db:"total"`
	CoverProductID *int64 `db:"cover_product_id"`
}

// The cover comes from the oldest product that has a photo, so it stays put
// as the catalog grows.
const coverProduct = `min(case when exists (
	select 1 from product_images
	where product_images.workspace_id = products.workspace_id and product_images.product_id = products.id
) then products.id end) as cover_product_id`

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
	summaries, err := db.Table("products").
		Select("category_id").
		SelectRaw("count(*) as total").
		SelectRaw(coverProduct).
		WhereEq("workspace_id", workspace.ID).
		WhereNotNull("category_id").
		GroupBy("category_id").
		Get[categorySummary](r)
	if err != nil {
		return web.Fail(err)
	}
	covers := make([]int64, 0, len(summaries))
	for _, summary := range summaries {
		if summary.CoverProductID != nil {
			covers = append(covers, *summary.CoverProductID)
		}
	}
	thumbs, err := productimages.New(workspace.ID).FirstThumbs(r, covers)
	if err != nil {
		return web.Fail(err)
	}
	for _, summary := range summaries {
		i, ok := index[summary.CategoryID]
		if !ok {
			continue
		}
		rows[i].Products = summary.Total
		if summary.CoverProductID != nil {
			rows[i].CoverURL = thumbs[*summary.CoverProductID]
		}
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": rows})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		category, err := admin.ScopedRoute[models.Category](access, r, "category")
		if err != nil {
			return err
		}
		err = catalogwrite.New(workspace.ID).DeleteCategory(r, category)
		if errors.Is(err, catalogwrite.ErrCategoryInUse) {
			return httperr.Invalid("delete", "Quitá esta categoría de sus productos antes de eliminarla.")
		}
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.categories.index", "workspace", workspace.ID).With("status", "Categoría eliminada.")
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
		if form.Slug == "" {
			form.Slug = catalogwrite.Slug(form.Name)
		}
		if form.Slug == "" {
			return httperr.Invalid("slug", "Escribí un identificador con letras o números.")
		}
		if _, err := catalogwrite.New(workspace.ID).SaveCategory(r, category, form.Name, form.Slug); err != nil {
			if errors.Is(err, catalogwrite.ErrSlugInUse) {
				return httperr.Invalid("slug", "Ya existe una categoría con ese identificador.")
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
