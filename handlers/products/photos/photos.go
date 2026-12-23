// Package photos loads many product photos at once. The page matches each
// file to a product by its name and sends them here one by one, so a dropped
// connection costs one photo and not the batch.
package photos

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
	"app/productimages"
)

type photoForm struct {
	Image *web.Upload `json:"image"`
}

func (f *photoForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Image, rule.Required, rule.Image, rule.Max(10240)))
}

type productRow struct {
	ID       int64  `json:"id" db:"id"`
	SKU      string `json:"sku" db:"sku"`
	Name     string `json:"name" db:"name"`
	HasPhoto bool   `json:"has_photo" db:"has_photo"`
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	products, err := db.Table("products").Select("id", "sku", "name").
		SelectRaw(`exists (select 1 from product_images
			where product_images.workspace_id = products.workspace_id
			and product_images.product_id = products.id) as has_photo`).
		WhereEq("workspace_id", access.Workspace.ID).
		OrderBy("name").OrderBy("id").Get[productRow](r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Photos", inertia.Props{"workspace": access.Workspace, "products": products})
}

// Store makes the photo the one buyers see, in place of the current one, so
// loading the same folder twice does not pile up copies.
func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[photoForm]()
	if err != nil {
		return web.Fail(err)
	}
	var image models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		product, err := admin.ScopedRoute[models.Product](access, r, "product")
		if err != nil {
			return err
		}
		image, err = productimages.New(access.Workspace.ID).ReplaceCover(r, product, form.Image)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	// The file is stored after the commit; when that fails its row is gone.
	stored, err := admin.Scoped[models.ProductImage](access).WhereEq("id", image.ID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if !stored {
		return web.Fail(errors.New("photos: the uploaded photo could not be stored"))
	}
	return web.NoContent()
}
