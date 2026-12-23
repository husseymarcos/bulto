package products

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogsearch"
	"app/catalogwrite"
	"app/handlers/admin"
	"app/httperr"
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
	// Image is the photo buyers see. On an existing product it takes the
	// place of the current one; RemoveImageID names a photo to delete instead.
	Image         *web.Upload `json:"image"`
	RemoveImageID *int64      `json:"remove_image_id"`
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
		rule.Field(&f.SKU, rule.Max(255)),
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
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	search, products, err := Page(r, access, admin.Scoped[models.Product](access).With("category"))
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
	return inertia.Render("Admin/Products", inertia.Props{"workspace": workspace, "products": rows, "search": search})
}

type searchFilter struct {
	Query string `json:"q"`
}

func (f *searchFilter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Query, rule.Max(catalogsearch.MaxLength)))
}

// Page is one page of the workspace's products by name, narrowed by what the
// member typed in the page's search box, which it also returns.
func Page(r *web.Request, access admin.Access, query *model.Builder[models.Product]) (string, *pagination.SimplePaginator[models.Product], error) {
	var filter searchFilter
	if err := r.QueryInto(&filter); err != nil {
		return "", nil, err
	}
	query, err := catalogsearch.Filter(r, query, access.Workspace.ID, filter.Query)
	if err != nil {
		return "", nil, err
	}
	products, err := query.OrderBy("name").OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return "", nil, err
	}
	return filter.Query, products.Appends(url.Values{"q": {filter.Query}}), nil
}

func Create(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	return editor(r, access, nil)
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	svc := productimages.New(workspace.ID)
	err = access.Write(r, func(r *web.Request) error {
		product, err := admin.ScopedRoute[models.Product](access, r, "product")
		if err != nil {
			return err
		}
		return svc.RemoveProduct(r, product)
	})
	if err != nil {
		return web.Fail(err)
	}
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
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	svc := productimages.New(workspace.ID)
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
		if form.Image != nil {
			_, err := svc.ReplaceCover(r, saved, form.Image)
			return err
		}
		if form.RemoveImageID != nil {
			return svc.RemoveFrom(r, saved, *form.RemoveImageID)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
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
		return models.Product{}, httperr.Invalid("category_id", "Elegí una categoría de esta empresa.")
	}
	if errors.Is(err, catalogwrite.ErrSKUInUse) {
		return models.Product{}, httperr.Invalid("sku", "Ya existe un producto con ese SKU.")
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
			return models.Product{}, httperr.Invalid(fmt.Sprintf("tiers.%d.id", tierErr.Index), "La presentación no pertenece a este producto o está repetida.")
		}
		if errors.As(err, &tierErr) && errors.Is(err, catalogwrite.ErrDuplicateTierLabel) {
			return models.Product{}, httperr.Invalid(fmt.Sprintf("tiers.%d.label", tierErr.Index), "Ya hay otra presentación con ese nombre.")
		}
		return models.Product{}, err
	}
	return saved, nil
}

func tiersFor(access admin.Access, product models.Product) *model.Builder[models.PackagingTier] {
	return admin.Scoped[models.PackagingTier](access).WhereEq("product_id", product.ID)
}
