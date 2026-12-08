package images

import (
	"fmt"

	"go.laravel.com/auth"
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

type imageForm struct {
	Image *web.Upload `json:"image"`
}

func (f *imageForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Image, rule.Required, rule.Image, rule.Max(10240)))
}

func Store(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	product, err := admin.Scoped[models.Product](workspace).FromRoute(r, "product")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdateProduct(&product)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[imageForm]()
	if err != nil {
		return web.Fail(err)
	}
	dir := fmt.Sprintf("products/%d", product.ID)
	storagePath, err := form.Image.Store(r, storage.Use("public"), dir)
	if err != nil {
		return web.Fail(err)
	}
	var image models.ProductImage
	err = admin.Write(r, workspace, func(r *web.Request) error {
		count, err := admin.Scoped[models.ProductImage](workspace).WhereEq("product_id", product.ID).Count(r)
		if err != nil {
			return err
		}
		image = models.ProductImage{
			WorkspaceID: workspace.ID, ProductID: product.ID,
			StoragePath: storagePath, SortOrder: int64(count),
		}
		return model.Create(r, &image)
	})
	if err != nil {
		_ = storage.Use("public").Delete(r, storagePath)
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
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	var image models.ProductImage
	err = admin.Write(r, workspace, func(r *web.Request) error {
		row, err := admin.Scoped[models.ProductImage](workspace).FromRoute(r, "image")
		if err != nil {
			return err
		}
		if err := auth.Authorize(r, models.UpdateProduct(&models.Product{
			ID: row.ProductID, WorkspaceID: workspace.ID,
		})); err != nil {
			return err
		}
		image = row
		return model.Delete(r, &row)
	})
	if err != nil {
		return web.Fail(err)
	}
	disk := storage.Use("public")
	_ = disk.Delete(r, image.StoragePath)
	if image.ThumbPath != nil {
		_ = disk.Delete(r, *image.ThumbPath)
	}
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", image.ProductID).
		With("status", "Foto eliminada.")
}

// View is the editor-ready shape of one product image.
type View struct {
	ID       int64  `json:"id"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumb_url"`
}

func Views(r *web.Request, workspace models.Workspace, product models.Product) ([]View, error) {
	rows, err := admin.Scoped[models.ProductImage](workspace).WhereEq("product_id", product.ID).
		OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(rows))
	disk := storage.Use("public")
	for _, row := range rows {
		url, err := disk.URL(r, row.StoragePath)
		if err != nil {
			return nil, err
		}
		view := View{ID: row.ID, URL: url, ThumbURL: url}
		if row.ThumbPath != nil {
			thumbURL, err := disk.URL(r, *row.ThumbPath)
			if err != nil {
				return nil, err
			}
			view.ThumbURL = thumbURL
		}
		views = append(views, view)
	}
	return views, nil
}
