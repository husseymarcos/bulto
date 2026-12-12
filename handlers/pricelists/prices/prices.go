package prices

import (
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

type priceForm struct {
	UnitPriceCents validation.Sometimes[*int64] `json:"unit_price_cents"`
}

func (f *priceForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.UnitPriceCents, rule.Min(0)))
}

type tierPrice struct {
	ID             int64   `json:"id"`
	Label          string  `json:"label"`
	UnitsPerPack   int64   `json:"units_per_pack"`
	UnitPriceCents *string `json:"unit_price_cents"`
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
	list, err := admin.ScopedRoute[models.PriceList](access, r, "list")
	if err != nil {
		return web.Fail(err)
	}
	products, err := admin.Scoped[models.Product](access).OrderBy("name").OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	productIDs := make([]int64, 0, len(products.Items()))
	for _, product := range products.Items() {
		productIDs = append(productIDs, product.ID)
	}
	var tiers []models.PackagingTier
	if len(productIDs) > 0 {
		tiers, err = admin.Scoped[models.PackagingTier](access).WhereIn("product_id", productIDs).
			OrderBy("sort_order").OrderBy("id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
	}
	tierIDs := make([]int64, 0, len(tiers))
	for _, tier := range tiers {
		tierIDs = append(tierIDs, tier.ID)
	}
	var items []models.PriceListItem
	if len(tierIDs) > 0 {
		items, err = admin.Scoped[models.PriceListItem](access).WhereEq("price_list_id", list.ID).
			WhereIn("packaging_tier_id", tierIDs).Get(r)
		if err != nil {
			return web.Fail(err)
		}
	}
	amounts := make(map[int64]*string, len(items))
	for _, item := range items {
		cents := strconv.FormatInt(item.UnitPriceCents, 10)
		amounts[item.PackagingTierID] = &cents
	}
	prices := make(map[int64][]tierPrice)
	for _, tier := range tiers {
		prices[tier.ProductID] = append(prices[tier.ProductID], tierPrice{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, UnitPriceCents: amounts[tier.ID],
		})
	}
	return inertia.Render("Admin/Prices", inertia.Props{
		"workspace": workspace, "list": list, "products": products, "prices": prices,
	})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		list, err := admin.ScopedRoute[models.PriceList](access, r, "list")
		if err != nil {
			return err
		}
		tier, err := admin.ScopedRoute[models.PackagingTier](access, r, "tier")
		if err != nil {
			return err
		}
		query := admin.Scoped[models.PriceListItem](access).WhereEq("price_list_id", list.ID).WhereEq("packaging_tier_id", tier.ID)
		item, err := query.First(r)
		if db.IsNotFound(err) {
			item = models.PriceListItem{WorkspaceID: workspace.ID, PriceListID: list.ID, PackagingTierID: tier.ID}
		} else if err != nil {
			return err
		}
		form, err := r.Validate[priceForm]()
		if err != nil {
			return err
		}

		cents, present := form.UnitPriceCents.Get()
		if !present {
			return admin.Invalid("unit_price_cents", "Ingresá un precio o enviá el campo vacío para quitarlo.")
		}
		if cents == nil {
			_, err := query.Delete(r)
			return err
		}
		if item.ID == 0 {
			item.UnitPriceCents = *cents
			return model.Create(r, &item)
		}
		return model.Update(r, &item, db.Values{"unit_price_cents": *cents})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Back().With("status", "Precio guardado.")
}
