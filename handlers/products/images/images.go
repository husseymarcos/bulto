package images

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
	"app/productimages"
)

type imageForm struct {
	Image *web.Upload `json:"image"`
}

func (f *imageForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Image, rule.Required, rule.Image, rule.Max(10240)))
}

func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	product, err := admin.ScopedRoute[models.Product](access, r, "product")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[imageForm]()
	if err != nil {
		return web.Fail(err)
	}
	svc := productimages.New(workspace.ID)
	err = access.Write(r, func(r *web.Request) error {
		_, err := svc.Attach(r, product, form.Image)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", product.ID).
		With("status", "Foto subida; la miniatura se genera en segundo plano.")
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	svc := productimages.New(workspace.ID)
	var image models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		product, err := admin.ScopedRoute[models.Product](access, r, "product")
		if err != nil {
			return err
		}
		row, err := admin.Scoped[models.ProductImage](access).WhereEq("product_id", product.ID).FromRoute(r, "image")
		if err != nil {
			return err
		}
		image = row
		return svc.Remove(r, row)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", image.ProductID).
		With("status", "Foto eliminada.")
}
