package products

import (
	"context"
	"errors"
	"fmt"
	"math"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/jobs"
	"app/models"
	"app/productimages"
)

type productForm struct {
	CategoryID  *int64             `json:"category_id"`
	SKU         string             `json:"sku"`
	Name        string             `json:"name"`
	Description *string            `json:"description"`
	StockStatus models.StockStatus `json:"stock_status"`
	Active      *bool              `json:"active"`
	Tiers       []tierForm         `json:"tiers"`
	// Image is the optional photo attached while creating a product. The
	// edit form never sends one; photos there go through the images handler.
	Image *web.Upload `json:"image"`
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
		rule.Field(&f.Image, rule.Image, rule.Max(10240)),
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

// productRow is one index row: the product plus the URL of its first
// photo's thumbnail (nil when it has none), used by the grid view.
type productRow struct {
	models.Product
	ThumbURL *string `json:"thumb_url"`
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
	products, err := admin.Scoped[models.Product](access).With("category").
		OrderBy("name").OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	ids := make([]int64, 0, len(products.Items()))
	for _, product := range products.Items() {
		ids = append(ids, product.ID)
	}
	thumbs, err := productimages.New(workspace.ID).FirstThumbs(r, ids)
	if err != nil {
		return web.Fail(err)
	}
	rows := products.Map(func(product models.Product) productRow {
		return productRow{Product: product, ThumbURL: thumbs[product.ID]}
	})
	return inertia.Render("Admin/Products", inertia.Props{"workspace": workspace, "products": rows})
}

func Create(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	return editor(r, access, nil)
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	product, err := admin.ScopedRoute[models.Product](access, r, "product")
	if err != nil {
		return web.Fail(err)
	}
	product.PackagingTiers, err = tiersFor(access, product).OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return editor(r, access, &product)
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
	svc := productimages.New(workspace.ID)
	var photos []models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		product, err := admin.ScopedRoute[models.Product](access, r, "product")
		if err != nil {
			return err
		}
		photos, err = svc.Images(r, product.ID)
		if err != nil {
			return err
		}
		return model.Delete(r, &product)
	})
	if err != nil {
		return web.Fail(err)
	}
	svc.DeleteFiles(r, photos)
	return web.RedirectRoute("admin.products.index", "workspace", workspace.ID).With("status", "Producto eliminado.")
}

func editor(r *web.Request, access admin.Access, product *models.Product) *web.Response {
	workspace := access.Workspace
	categories, err := admin.Scoped[models.Category](access).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	var productImages []productimages.View
	if product != nil {
		productImages, err = productimages.New(workspace.ID).Views(r, *product)
		if err != nil {
			return web.Fail(err)
		}
	}
	return inertia.Render("Admin/ProductEditor", inertia.Props{
		"workspace": workspace, "product": product, "categories": categories, "images": productImages,
	})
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
	svc := productimages.New(workspace.ID)
	var attached models.ProductImage
	err = access.Write(r, func(r *web.Request) error {
		product := models.Product{WorkspaceID: workspace.ID}
		if !creating {
			existing, err := admin.ScopedRoute[models.Product](access, r, "product")
			if err != nil {
				return err
			}
			product = existing
		}
		form, err := r.Validate[productForm]()
		if err != nil {
			return err
		}
		saved, err := saveProduct(r, access, product, form)
		if err != nil {
			return err
		}
		if creating && form.Image != nil {
			attached, err = svc.Attach(r, saved, form.Image)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// A rolled-back transaction leaves no product or photo row;
		// remove the stored upload too when Attach recorded one.
		svc.DeleteFiles(r, []models.ProductImage{attached})
		return web.Fail(err)
	}
	if attached.ID != 0 {
		if _, err := queue.Dispatch(r, jobs.OptimizeProductImage{
			WorkspaceID: workspace.ID, ProductImageID: attached.ID,
		}); err != nil {
			return web.Fail(err)
		}
	}
	return web.RedirectRoute("admin.products.index", "workspace", workspace.ID).With("status", "Producto guardado.")
}

func saveProduct(ctx context.Context, access admin.Access, product models.Product, form productForm) (models.Product, error) {
	writes := catalogwrite.New(access.Workspace.ID)
	saved, err := writes.SaveProduct(ctx, product, catalogwrite.ProductInput{
		CategoryID:  form.CategoryID,
		SKU:         form.SKU,
		Name:        form.Name,
		Description: form.Description,
		StockStatus: form.StockStatus,
		Active:      *form.Active,
	})
	if errors.Is(err, catalogwrite.ErrCategoryNotFound) {
		return models.Product{}, admin.Invalid("category_id", "Elegí una categoría de esta empresa.")
	}
	if errors.Is(err, catalogwrite.ErrSKUInUse) {
		return models.Product{}, admin.Invalid("sku", "Ya existe un producto con ese SKU.")
	}
	if err != nil {
		return models.Product{}, err
	}
	tiers := make([]catalogwrite.TierInput, 0, len(form.Tiers))
	for _, tier := range form.Tiers {
		tiers = append(tiers, catalogwrite.TierInput{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, MinPacks: tier.MinPacks,
		})
	}
	if _, err := writes.SetTiers(ctx, saved, tiers); err != nil {
		var tierErr *catalogwrite.Error
		if errors.As(err, &tierErr) && errors.Is(err, catalogwrite.ErrTierNotOnProduct) {
			return models.Product{}, admin.Invalid(fmt.Sprintf("tiers.%d.id", tierErr.Index), "La presentación no pertenece a este producto o está repetida.")
		}
		return models.Product{}, err
	}
	return saved, nil
}

func tiersFor(access admin.Access, product models.Product) *model.Builder[models.PackagingTier] {
	return admin.Scoped[models.PackagingTier](access).WhereEq("product_id", product.ID)
}
