package images

import (
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/jobs"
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
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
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
	var image models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		var err error
		image, err = svc.Attach(r, product, form.Image)
		return err
	})
	if err != nil {
		// The transaction rolled back any row Attach recorded; do
		// not leave its stored file behind.
		svc.DeleteFiles(r, []models.ProductImage{image})
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.OptimizeProductImage{
		WorkspaceID: workspace.ID, ProductImageID: image.ID,
	}); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", product.ID).
		With("status", "Foto subida; la miniatura se genera en segundo plano.")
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
		return svc.Delete(r, row)
	})
	if err != nil {
		return web.Fail(err)
	}
	svc.DeleteFiles(r, []models.ProductImage{image})
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", image.ProductID).
		With("status", "Foto eliminada.")
}
