package products

import (
	"context"
	"fmt"
	"math"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/products/images"
	"app/models"
)

type productForm struct {
	CategoryID  *int64             `json:"category_id"`
	SKU         string             `json:"sku"`
	Name        string             `json:"name"`
	Description *string            `json:"description"`
	StockStatus models.StockStatus `json:"stock_status"`
	Active      *bool              `json:"active"`
	Tiers       []tierForm         `json:"tiers"`
}

type tierForm struct {
	ID           int64  `json:"id"`
	Label        string `json:"label"`
	UnitsPerPack int64  `json:"units_per_pack"`
	MinPacks     int64  `json:"min_packs"`
}

func (f *productForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CategoryID, rule.Min(1)),
		rule.Field(&f.SKU, rule.Required, rule.Max(255)),
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.StockStatus, rule.Required, rule.In(models.InStock, models.LowStock, models.OutOfStock)),
		rule.Field(&f.Active, rule.Required),
		rule.Field(&f.Tiers, rule.Required),
	)
}

func (f *tierForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Min(0)),
		rule.Field(&f.Label, rule.Required, rule.Max(255)),
		rule.Field(&f.UnitsPerPack, rule.Required, rule.Min(1), rule.Max(math.MaxInt32)),
		rule.Field(&f.MinPacks, rule.Required, rule.Min(1), rule.Max(math.MaxInt32)),
	)
}

func Index(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	products, err := admin.Scoped[models.Product](workspace).With("category").
		OrderBy("name").OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Products", inertia.Props{"workspace": workspace, "products": products})
}

func Create(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	return editor(r, workspace, nil)
}

func Edit(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	product, err := admin.Scoped[models.Product](workspace).FromRoute(r, "product")
	if err != nil {
		return web.Fail(err)
	}
	product.PackagingTiers, err = tiersFor(workspace, product).OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return editor(r, workspace, &product)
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
		product, err := admin.Scoped[models.Product](workspace).FromRoute(r, "product")
		if err != nil {
			return err
		}
		if err := auth.Authorize(r, models.DeleteProduct(&product)); err != nil {
			return err
		}
		return model.Delete(r, &product)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.index", "workspace", workspace.ID).With("status", "Producto eliminado.")
}

func editor(r *web.Request, workspace models.Workspace, product *models.Product) *web.Response {
	categories, err := admin.Scoped[models.Category](workspace).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	var productImages []images.View
	if product != nil {
		productImages, err = images.Views(r, workspace, *product)
		if err != nil {
			return web.Fail(err)
		}
	}
	return inertia.Render("Admin/ProductEditor", inertia.Props{
		"workspace": workspace, "product": product, "categories": categories, "images": productImages,
	})
}

func save(r *web.Request, creating bool) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		product := models.Product{WorkspaceID: workspace.ID}
		ability := models.CreateProduct(&workspace)
		if !creating {
			existing, err := admin.Scoped[models.Product](workspace).FromRoute(r, "product")
			if err != nil {
				return err
			}
			product = existing
			ability = models.UpdateProduct(&product)
		}
		if err := auth.Authorize(r, ability); err != nil {
			return err
		}
		form, err := r.Validate[productForm]()
		if err != nil {
			return err
		}
		return saveProduct(r, workspace, product, form)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.products.index", "workspace", workspace.ID).With("status", "Producto guardado.")
}

func saveProduct(ctx context.Context, workspace models.Workspace, product models.Product, form productForm) error {
	if form.CategoryID != nil {
		found, err := admin.Scoped[models.Category](workspace).WhereEq("id", *form.CategoryID).Exists(ctx)
		if err != nil {
			return err
		}
		if !found {
			return admin.Invalid("category_id", "Elegí una categoría de este espacio.")
		}
	}
	exists, err := admin.Scoped[models.Product](workspace).WhereEq("sku", form.SKU).WhereNe("id", product.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if exists {
		return admin.Invalid("sku", "Ya existe un producto con ese SKU.")
	}
	if product.ID == 0 {
		product.CategoryID, product.SKU, product.Name = form.CategoryID, form.SKU, form.Name
		product.Description, product.StockStatus, product.Active = form.Description, form.StockStatus, *form.Active
		if err := model.Create(ctx, &product); err != nil {
			return err
		}
	} else if err := model.Update(ctx, &product, db.Values{
		"category_id": form.CategoryID, "sku": form.SKU, "name": form.Name,
		"description": form.Description, "stock_status": form.StockStatus, "active": *form.Active,
	}); err != nil {
		return err
	}

	return saveTiers(ctx, workspace, product, form.Tiers)
}

func tiersFor(workspace models.Workspace, product models.Product) *model.Builder[models.PackagingTier] {
	return admin.Scoped[models.PackagingTier](workspace).WhereEq("product_id", product.ID)
}

func saveTiers(ctx context.Context, workspace models.Workspace, product models.Product, forms []tierForm) error {
	tiers, err := tiersFor(workspace, product).Get(ctx)
	if err != nil {
		return err
	}
	remaining := make(map[int64]models.PackagingTier, len(tiers))
	for _, tier := range tiers {
		remaining[tier.ID] = tier
	}
	for order, form := range forms {
		tier := models.PackagingTier{WorkspaceID: workspace.ID, ProductID: product.ID}
		if form.ID != 0 {
			var found bool
			tier, found = remaining[form.ID]
			if !found {
				return admin.Invalid(fmt.Sprintf("tiers.%d.id", order), "La presentación no pertenece a este producto o está repetida.")
			}
			delete(remaining, form.ID)
		}
		if err := auth.Authorize(ctx, models.ManagePackagingTier(&tier)); err != nil {
			return err
		}
		if tier.ID == 0 {
			tier.Label, tier.UnitsPerPack, tier.MinPacks, tier.SortOrder = form.Label, form.UnitsPerPack, form.MinPacks, int64(order)
			if err := model.Create(ctx, &tier); err != nil {
				return err
			}
		} else if err := model.Update(ctx, &tier, db.Values{
			"label": form.Label, "units_per_pack": form.UnitsPerPack, "min_packs": form.MinPacks, "sort_order": order,
		}); err != nil {
			return err
		}
	}
	for _, tier := range remaining {
		if err := auth.Authorize(ctx, models.ManagePackagingTier(&tier)); err != nil {
			return err
		}
		if err := model.Delete(ctx, &tier); err != nil {
			return err
		}
	}
	return nil
}
