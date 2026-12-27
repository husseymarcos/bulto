package categories

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/httperr"
	"app/models"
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

// categoryScan is one index row straight from the database: the category
// plus its product count and its cover photo's path.
type categoryScan struct {
	ID       int64
	Name     string
	Slug     string
	Products int     `db:"products_count"`
	Thumb    *string `db:"thumb_path"`
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	// One query for every card: the count and the cover photo ride along as
	// correlated subqueries. The cover is the first photo of the oldest
	// product that has one, so it stays put as the catalog grows; a thumb
	// path falls back to the storage path exactly as FirstThumbs did.
	rows, err := db.Table("categories").
		Select("categories.id", "categories.name", "categories.slug").
		SelectRaw("(select count(*) from products"+
			" where products.workspace_id = categories.workspace_id"+
			" and products.category_id = categories.id) as products_count").
		SelectRaw(`(select coalesce(nullif(product_images.thumb_path, ''), product_images.storage_path)
			from product_images
			join products on products.id = product_images.product_id
				and products.workspace_id = product_images.workspace_id
			where product_images.workspace_id = categories.workspace_id
			  and products.category_id = categories.id
			order by products.id, product_images.sort_order, product_images.id
			limit 1) as thumb_path`).
		WhereEq("categories.workspace_id", workspace.ID).
		OrderBy("categories.name").OrderBy("categories.id").
		Get[categoryScan](r)
	if err != nil {
		return web.Fail(err)
	}
	disk := storage.Use("public")
	cards := make([]categoryRow, len(rows))
	for i, row := range rows {
		cards[i] = categoryRow{ID: row.ID, Name: row.Name, Slug: row.Slug, Products: row.Products}
		if row.Thumb != nil {
			url, err := disk.URL(r, *row.Thumb)
			if err != nil {
				return web.Fail(err)
			}
			cards[i].CoverURL = &url
		}
	}
	return inertia.Render("Admin/Categories", inertia.Props{"workspace": workspace, "categories": cards})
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
