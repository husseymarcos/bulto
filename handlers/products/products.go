package products

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/storage"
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

// Row adds the first public thumbnail and, on the products index, the category name.
type Row struct {
	models.Product
	ThumbPath    *string       `json:"-"`
	ThumbURL     *string       `json:"thumb_url" db:"-"`
	CategoryName *string       `json:"-"`
	Category     *categoryName `json:"category,omitempty" db:"-"`
}

type categoryName struct {
	Name string `json:"name"`
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	search, rows, err := Page(r, access, true)
	if err != nil {
		return web.Fail(err)
	}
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
func Page(r *web.Request, access admin.Access, withCategory bool) (string, *pagination.SimplePaginator[Row], error) {
	var filter searchFilter
	if err := r.QueryInto(&filter); err != nil {
		return "", nil, err
	}
	query, err := catalogsearch.Filter(r, admin.Scoped[models.Product](access), access.Workspace.ID, filter.Query)
	if err != nil {
		return "", nil, err
	}
	rows := query.OrderBy("name").OrderBy("id").
		Select("id", "workspace_id", "category_id", "sku", "name", "description", "stock_status", "active", "sort_order", "created_at", "updated_at").
		SelectRaw(`(select coalesce(nullif(thumb_path, ''), storage_path)
			from product_images
			where product_images.workspace_id = products.workspace_id
			  and product_images.product_id = products.id
			order by sort_order, id limit 1) as thumb_path`)
	if withCategory {
		rows = rows.SelectRaw(`(select name from categories
			where categories.workspace_id = products.workspace_id
			  and categories.id = products.category_id) as category_name`)
	}
	products, err := rows.SimplePaginate[Row](r, r.Page(30))
	if err != nil {
		return "", nil, err
	}
	disk := storage.Use("public")
	for i := range products.Items() {
		row := &products.Items()[i]
		if row.CategoryName != nil {
			row.Category = &categoryName{Name: *row.CategoryName}
		}
		if row.ThumbPath != nil {
			thumb, err := disk.URL(r, *row.ThumbPath)
			if err != nil {
				return "", nil, err
			}
			row.ThumbURL = &thumb
		}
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

// editorRow is one row of the editor's three-branch UNION ALL: branch 1
// is every product column (p_) plus every tier column (t_) of one tier,
// with t_id null on the tierless product row; branch 2 is every category
// column (c_); branch 3 is one photo's id, paths, and sort order (i_).
// Every branch selects all 32 columns in this order, padding the slots
// it does not fill with NULL, so every field but the branch marker is a
// pointer that scans a pad as nil. Decode strictly by branch.
type editorRow struct {
	Branch int `db:"branch"`

	PID          *int64              `db:"p_id"`
	PWorkspaceID *int64              `db:"p_workspace_id"`
	PCategoryID  *int64              `db:"p_category_id"`
	PSKU         *string             `db:"p_sku"`
	PName        *string             `db:"p_name"`
	PDescription *string             `db:"p_description"`
	PStockStatus *models.StockStatus `db:"p_stock_status"`
	PActive      *bool               `db:"p_active"`
	PSortOrder   *int64              `db:"p_sort_order"`
	PCreatedAt   *time.Time          `db:"p_created_at"`
	PUpdatedAt   *time.Time          `db:"p_updated_at"`

	TID           *int64     `db:"t_id"`
	TWorkspaceID  *int64     `db:"t_workspace_id"`
	TProductID    *int64     `db:"t_product_id"`
	TLabel        *string    `db:"t_label"`
	TUnitsPerPack *int64     `db:"t_units_per_pack"`
	TMinPacks     *int64     `db:"t_min_packs"`
	TSortOrder    *int64     `db:"t_sort_order"`
	TCreatedAt    *time.Time `db:"t_created_at"`
	TUpdatedAt    *time.Time `db:"t_updated_at"`

	CID          *int64     `db:"c_id"`
	CWorkspaceID *int64     `db:"c_workspace_id"`
	CName        *string    `db:"c_name"`
	CSlug        *string    `db:"c_slug"`
	CSortOrder   *int64     `db:"c_sort_order"`
	CCreatedAt   *time.Time `db:"c_created_at"`
	CUpdatedAt   *time.Time `db:"c_updated_at"`

	IID          *int64  `db:"i_id"`
	IStoragePath *string `db:"i_storage_path"`
	IThumbPath   *string `db:"i_thumb_path"`
	ISortOrder   *int64  `db:"i_sort_order"`
}

// The NULL pads that align each UNION ALL branch to the same 32 columns.
const (
	editorProductTierNulls = "null as p_id, null as p_workspace_id, null as p_category_id, " +
		"null as p_sku, null as p_name, null as p_description, null as p_stock_status, " +
		"null as p_active, null as p_sort_order, null as p_created_at, null as p_updated_at, " +
		"null as t_id, null as t_workspace_id, null as t_product_id, null as t_label, " +
		"null as t_units_per_pack, null as t_min_packs, null as t_sort_order, " +
		"null as t_created_at, null as t_updated_at"
	editorCategoryNulls = "null as c_id, null as c_workspace_id, null as c_name, " +
		"null as c_slug, null as c_sort_order, null as c_created_at, null as c_updated_at"
	editorImageNulls = "null as i_id, null as i_storage_path, null as i_thumb_path, null as i_sort_order"
)

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	id, err := r.PathInt("product")
	if err != nil {
		return web.Fail(&db.NotFoundError{Table: "products"})
	}
	// The editor's whole load in one statement: branch 1 is the product
	// and its tiers (a tierless product is one row with null tier
	// columns), branch 2 every category in the workspace, branch 3 the
	// product's photos. No branch reads in a relied-on order, so each
	// slice is sorted in Go from its carried keys below. Zero branch-1
	// rows means no such product in this workspace (the old 404).
	productBranch := db.Table("products").
		LeftJoinOn("packaging_tiers", func(q *db.Query) *db.Query {
			return q.WhereColumn("packaging_tiers.product_id", "=", "products.id").
				WhereColumn("packaging_tiers.workspace_id", "=", "products.workspace_id")
		}).
		WhereEq("products.workspace_id", workspace.ID).
		WhereEq("products.id", id).
		SelectRaw("1 as branch").
		Select("products.id as p_id", "products.workspace_id as p_workspace_id", "products.category_id as p_category_id",
			"products.sku as p_sku", "products.name as p_name", "products.description as p_description",
			"products.stock_status as p_stock_status", "products.active as p_active", "products.sort_order as p_sort_order",
			"products.created_at as p_created_at", "products.updated_at as p_updated_at",
			"packaging_tiers.id as t_id", "packaging_tiers.workspace_id as t_workspace_id", "packaging_tiers.product_id as t_product_id",
			"packaging_tiers.label as t_label", "packaging_tiers.units_per_pack as t_units_per_pack", "packaging_tiers.min_packs as t_min_packs",
			"packaging_tiers.sort_order as t_sort_order", "packaging_tiers.created_at as t_created_at", "packaging_tiers.updated_at as t_updated_at").
		SelectRaw(editorCategoryNulls + ", " + editorImageNulls)
	categoriesBranch := db.Table("categories").
		WhereEq("workspace_id", workspace.ID).
		SelectRaw("2 as branch").
		SelectRaw(editorProductTierNulls).
		Select("id as c_id", "workspace_id as c_workspace_id", "name as c_name", "slug as c_slug",
			"sort_order as c_sort_order", "created_at as c_created_at", "updated_at as c_updated_at").
		SelectRaw(editorImageNulls)
	imagesBranch := db.Table("product_images").
		WhereEq("workspace_id", workspace.ID).
		WhereEq("product_id", id).
		SelectRaw("3 as branch").
		SelectRaw(editorProductTierNulls).
		SelectRaw(editorCategoryNulls).
		Select("id as i_id", "storage_path as i_storage_path", "thumb_path as i_thumb_path", "sort_order as i_sort_order")
	rows, err := productBranch.UnionAll(categoriesBranch).UnionAll(imagesBranch).Get[editorRow](r)
	if err != nil {
		return web.Fail(err)
	}
	var first *editorRow
	tiers := make([]models.PackagingTier, 0)
	categories := make([]models.Category, 0)
	images := make([]models.ProductImage, 0)
	for i := range rows {
		row := &rows[i]
		switch row.Branch {
		case 1:
			if first == nil {
				first = row
			}
			if row.TID == nil {
				continue
			}
			tiers = append(tiers, models.PackagingTier{
				ID: *row.TID, WorkspaceID: *row.TWorkspaceID, ProductID: *row.TProductID,
				Label: *row.TLabel, UnitsPerPack: *row.TUnitsPerPack, MinPacks: *row.TMinPacks,
				SortOrder: *row.TSortOrder, CreatedAt: *row.TCreatedAt, UpdatedAt: *row.TUpdatedAt,
			})
		case 2:
			categories = append(categories, models.Category{
				ID: *row.CID, WorkspaceID: *row.CWorkspaceID, Name: *row.CName, Slug: *row.CSlug,
				SortOrder: *row.CSortOrder, CreatedAt: *row.CCreatedAt, UpdatedAt: *row.CUpdatedAt,
			})
		case 3:
			images = append(images, models.ProductImage{
				ID: *row.IID, StoragePath: *row.IStoragePath, ThumbPath: row.IThumbPath, SortOrder: *row.ISortOrder,
			})
		}
	}
	if first == nil {
		return web.Fail(&db.NotFoundError{Table: "products"})
	}
	slices.SortStableFunc(tiers, func(a, b models.PackagingTier) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	slices.SortStableFunc(categories, func(a, b models.Category) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	slices.SortStableFunc(images, func(a, b models.ProductImage) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	product := models.Product{
		ID: *first.PID, WorkspaceID: *first.PWorkspaceID, CategoryID: first.PCategoryID,
		SKU: *first.PSKU, Name: *first.PName, Description: first.PDescription,
		StockStatus: *first.PStockStatus, Active: *first.PActive, SortOrder: *first.PSortOrder,
		CreatedAt: *first.PCreatedAt, UpdatedAt: *first.PUpdatedAt,
		PackagingTiers: tiers,
	}
	productImages, err := productimages.New(workspace.ID).ViewsFromRows(r, images)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/ProductEditor", inertia.Props{
		"workspace": workspace, "product": &product, "categories": categories, "images": productImages,
	})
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
