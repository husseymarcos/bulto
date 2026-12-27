package prices

import (
	"context"
	"errors"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/products"
	"app/httperr"
	"app/models"
	"app/pricelists"
)

// priceProduct is the prices page's row: the page renders only id, name
// and sku (photos ride the separate photos map), so the full Product's
// other fields never ship.
type priceProduct struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

// priceForm accepts one price, per unit or for the whole pack, in major units
// as typed ("266,80"). Major
// units are parsed to integer cents in Go; no floating-point money anywhere.
type priceForm struct {
	UnitPrice validation.Sometimes[*string] `json:"unit_price"`
	PackPrice validation.Sometimes[*string] `json:"pack_price"`
}

// Index loads the page before the list because its product IDs scope
// the folded list+prices query; a page failure therefore answers
// before a missing list's 404.
func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	listID, err := strconv.ParseInt(r.PathValue("list"), 10, 64)
	if err != nil {
		return web.Fail(&db.NotFoundError{Table: "price_lists"})
	}
	search, page, err := products.Page(r, access, false)
	if err != nil {
		return web.Fail(err)
	}
	productIDs := make([]int64, 0, len(page.Items()))
	photos := make(map[int64]string)
	for _, product := range page.Items() {
		productIDs = append(productIDs, product.ID)
		if product.ThumbURL != nil {
			photos[product.ID] = *product.ThumbURL
		}
	}
	list, prices, err := pricelists.New(workspace.ID).ListAndProductPrices(r, listID, productIDs)
	if err != nil {
		return web.Fail(err)
	}
	items := page.Map(func(row products.Row) priceProduct {
		return priceProduct{ID: row.ID, Name: row.Name, SKU: row.SKU}
	})
	return inertia.Render("Admin/Prices", inertia.Props{
		"workspace": workspace, "list": list, "products": items, "prices": prices, "photos": photos, "search": search,
	})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		list, tier, err := loadListAndTier(r, access)
		if err != nil {
			return err
		}
		form, err := r.Validate[priceForm]()
		if err != nil {
			return err
		}
		if err := form.store(r, pricelists.New(workspace.ID), list, tier); err != nil {
			if errors.Is(err, pricelists.ErrListNotFound) || errors.Is(err, pricelists.ErrTierNotFound) {
				return auth.DenyAsNotFound()
			}
			return err
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Back().With("status", "Precio guardado.")
}

// listTierRow is the joined list+tier scan: every column of both tables
// under l_/t_ aliases (id, workspace_id, and timestamps collide).
type listTierRow struct {
	LID          int64           `db:"l_id"`
	LWorkspaceID int64           `db:"l_workspace_id"`
	LName        string          `db:"l_name"`
	LCurrency    models.Currency `db:"l_currency"`
	LShowPrices  bool            `db:"l_show_prices"`
	LIsDefault   bool            `db:"l_is_default"`
	LCreatedAt   time.Time       `db:"l_created_at"`
	LUpdatedAt   time.Time       `db:"l_updated_at"`

	TID           *int64     `db:"t_id"`
	TWorkspaceID  *int64     `db:"t_workspace_id"`
	TProductID    *int64     `db:"t_product_id"`
	TLabel        *string    `db:"t_label"`
	TUnitsPerPack *int64     `db:"t_units_per_pack"`
	TMinPacks     *int64     `db:"t_min_packs"`
	TSortOrder    *int64     `db:"t_sort_order"`
	TCreatedAt    *time.Time `db:"t_created_at"`
	TUpdatedAt    *time.Time `db:"t_updated_at"`
}

// loadListAndTier loads the route price list and packaging tier in one
// trip, with today's 404s: an unparseable or missing list fails as
// price_lists first, then an unparseable or missing tier as
// packaging_tiers. Both loads were workspace-scoped only (tiers belong
// to products, not lists), and the join reproduces exactly that.
func loadListAndTier(r *web.Request, access admin.Access) (models.PriceList, models.PackagingTier, error) {
	workspaceID := access.Workspace.ID
	listID, err := strconv.ParseInt(r.PathValue("list"), 10, 64)
	if err != nil {
		return models.PriceList{}, models.PackagingTier{}, &db.NotFoundError{Table: "price_lists"}
	}
	tierID, err := strconv.ParseInt(r.PathValue("tier"), 10, 64)
	if err != nil {
		return models.PriceList{}, models.PackagingTier{}, &db.NotFoundError{Table: "packaging_tiers"}
	}
	rows, err := db.Table("price_lists").
		LeftJoinOn("packaging_tiers", func(q *db.Query) *db.Query {
			return q.WhereEq("packaging_tiers.id", tierID).
				WhereEq("packaging_tiers.workspace_id", workspaceID)
		}).
		WhereEq("price_lists.id", listID).
		WhereEq("price_lists.workspace_id", workspaceID).
		Select("price_lists.id as l_id", "price_lists.workspace_id as l_workspace_id", "price_lists.name as l_name",
			"price_lists.currency as l_currency", "price_lists.show_prices as l_show_prices",
			"price_lists.is_default as l_is_default", "price_lists.created_at as l_created_at",
			"price_lists.updated_at as l_updated_at",
			"packaging_tiers.id as t_id", "packaging_tiers.workspace_id as t_workspace_id", "packaging_tiers.product_id as t_product_id",
			"packaging_tiers.label as t_label", "packaging_tiers.units_per_pack as t_units_per_pack", "packaging_tiers.min_packs as t_min_packs",
			"packaging_tiers.sort_order as t_sort_order", "packaging_tiers.created_at as t_created_at",
			"packaging_tiers.updated_at as t_updated_at").
		Limit(1).
		Get[listTierRow](r)
	if err != nil {
		return models.PriceList{}, models.PackagingTier{}, err
	}
	if len(rows) == 0 {
		return models.PriceList{}, models.PackagingTier{}, &db.NotFoundError{Table: "price_lists"}
	}
	row := rows[0]
	if row.TID == nil {
		return models.PriceList{}, models.PackagingTier{}, &db.NotFoundError{Table: "packaging_tiers"}
	}
	list := models.PriceList{
		ID: row.LID, WorkspaceID: row.LWorkspaceID, Name: row.LName, Currency: row.LCurrency,
		ShowPrices: row.LShowPrices, IsDefault: row.LIsDefault,
		CreatedAt: row.LCreatedAt, UpdatedAt: row.LUpdatedAt,
	}
	tier := models.PackagingTier{
		ID: *row.TID, WorkspaceID: *row.TWorkspaceID, ProductID: *row.TProductID,
		Label: *row.TLabel, UnitsPerPack: *row.TUnitsPerPack, MinPacks: *row.TMinPacks,
		SortOrder: *row.TSortOrder, CreatedAt: *row.TCreatedAt, UpdatedAt: *row.TUpdatedAt,
	}
	return list, tier, nil
}

// store saves whichever price was sent: per unit, or the closed one of a pack.
// An empty one clears the price.
func (f priceForm) store(ctx context.Context, lists pricelists.Service, list models.PriceList, tier models.PackagingTier) error {
	field, typed := "pack_price", f.PackPrice
	if _, sent := typed.Get(); !sent {
		field, typed = "unit_price", f.UnitPrice
	}
	text, sent := typed.Get()
	if !sent {
		return httperr.Invalid("unit_price", "Ingresá un precio o dejá el campo vacío para quitarlo.")
	}
	if text == nil {
		return lists.SetPriceForTier(ctx, list, tier, nil)
	}
	cents, present, err := pricelists.ParsePrice(*text)
	switch {
	case err != nil:
		return httperr.Invalid(field, "Ingresá un precio válido, por ejemplo 1.234,56.")
	case !present:
		return lists.SetPriceForTier(ctx, list, tier, nil)
	case field == "pack_price":
		return lists.SetPackPriceForTier(ctx, list, tier, cents)
	}
	return lists.SetPriceForTier(ctx, list, tier, &cents)
}
