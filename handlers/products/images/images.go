package images

import (
	"fmt"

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
	if err := Attach(r, access, product, form.Image); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.edit", "workspace", workspace.ID, "product", product.ID).
		With("status", "Foto subida; la miniatura se genera en segundo plano.")
}

// Attach stores one uploaded photo on an existing product, records it after
// the product's current photos, and queues the WebP thumbnail job. The
// product-create flow reuses it right after the product row exists, so both
// paths generate thumbnails the same way.
func Attach(r *web.Request, access admin.Access, product models.Product, upload *web.Upload) error {
	dir := fmt.Sprintf("products/%d", product.ID)
	storagePath, err := upload.Store(r, storage.Use("public"), dir)
	if err != nil {
		return err
	}
	var image models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		count, err := admin.Scoped[models.ProductImage](access).WhereEq("product_id", product.ID).Count(r)
		if err != nil {
			return err
		}
		image = models.ProductImage{
			WorkspaceID: access.Workspace.ID, ProductID: product.ID,
			StoragePath: storagePath, SortOrder: int64(count),
		}
		return model.Create(r, &image)
	})
	if err != nil {
		_ = storage.Use("public").Delete(r, storagePath)
		return err
	}
	if _, err := queue.Dispatch(r, jobs.OptimizeProductImage{
		WorkspaceID: access.Workspace.ID, ProductImageID: image.ID,
	}); err != nil {
		return err
	}
	return nil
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

// FirstThumbs resolves the public URL of each product's first photo
// (lowest sort order), preferring its generated thumbnail. Products
// without photos are absent from the result.
func FirstThumbs(r *web.Request, access admin.Access, productIDs []int64) (map[int64]*string, error) {
	thumbs := make(map[int64]*string, len(productIDs))
	if len(productIDs) == 0 {
		return thumbs, nil
	}
	rows, err := admin.Scoped[models.ProductImage](access).WhereIn("product_id", productIDs).
		OrderBy("sort_order").OrderBy("id").Limit(1).LimitPer("product_id").Get(r)
	if err != nil {
		return nil, err
	}
	disk := storage.Use("public")
	for _, row := range rows {
		path := row.StoragePath
		if row.ThumbPath != nil && *row.ThumbPath != "" {
			path = *row.ThumbPath
		}
		url, err := disk.URL(r, path)
		if err != nil {
			return nil, err
		}
		thumbs[row.ProductID] = &url
	}
	return thumbs, nil
}

// View is the editor-ready shape of one product image.
type View struct {
	ID       int64  `json:"id"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumb_url"`
}

func Views(r *web.Request, access admin.Access, product models.Product) ([]View, error) {
	rows, err := admin.Scoped[models.ProductImage](access).WhereEq("product_id", product.ID).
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
