package product

import (
	"context"
	"errors"
	"fmt"
	"math"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/handlers/links"
	"app/handlers/onboarding"
	"app/models"
)

// productForm is the wizard's one product, sold by the unit and optionally
// by the box and the bulk pack. Prices are per unit, in minor units.
type productForm struct {
	Name           string `json:"name"`
	SKU            string `json:"sku"`
	UnitPriceCents *int64 `json:"unit_price_cents"`
	BoxUnits       *int64 `json:"box_units"`
	BoxPriceCents  *int64 `json:"box_price_cents"`
	PackUnits      *int64 `json:"pack_units"`
	PackPriceCents *int64 `json:"pack_price_cents"`
}

const maxCents = 1_000_000_000_000

func (f *productForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.SKU, rule.Required, rule.Max(255)),
		rule.Field(&f.UnitPriceCents, rule.Required, rule.Min(0), rule.Max(maxCents)),
		rule.Field(&f.BoxUnits, rule.Min(2), rule.Max(math.MaxInt32)),
		rule.Field(&f.BoxPriceCents, rule.Min(0), rule.Max(maxCents)),
		rule.Field(&f.PackUnits, rule.Min(2), rule.Max(math.MaxInt32)),
		rule.Field(&f.PackPriceCents, rule.Min(0), rule.Max(maxCents)),
	)
}

// tier is one packaging tier the form asks for, with its price.
type tier struct {
	input catalogwrite.TierInput
	cents int64
}

func (f productForm) tiers() ([]tier, error) {
	tiers := []tier{{catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, *f.UnitPriceCents}}
	for _, pack := range []struct {
		name, field  string
		units, cents *int64
	}{
		{"Caja", "box", f.BoxUnits, f.BoxPriceCents},
		{"Bulto", "pack", f.PackUnits, f.PackPriceCents},
	} {
		if pack.units == nil && pack.cents == nil {
			continue
		}
		if pack.units == nil {
			return nil, admin.Invalid(pack.field+"_units", "Poné cuántas unidades trae este empaque.")
		}
		if pack.cents == nil {
			return nil, admin.Invalid(pack.field+"_price_cents", "Poné el precio por unidad de este empaque.")
		}
		tiers = append(tiers, tier{catalogwrite.TierInput{
			Label: fmt.Sprintf("%s x%d", pack.name, *pack.units), UnitsPerPack: *pack.units, MinPacks: 1,
		}, *pack.cents})
	}
	return tiers, nil
}

func Create(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	props := inertia.Props{"workspace": access.Workspace, "product": nil, "prices": map[int64]int64{}}
	product, err := admin.Scoped[models.Product](access).OrderBy("id").First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err == nil {
		product.PackagingTiers, err = admin.Scoped[models.PackagingTier](access).
			WhereEq("product_id", product.ID).OrderBy("sort_order").OrderBy("id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		prices, err := tierPrices(r, access, product.PackagingTiers)
		if err != nil {
			return web.Fail(err)
		}
		props["product"], props["prices"] = product, prices
	}
	return inertia.Render("Onboarding/Product", props)
}

// Store saves the wizard's product (replacing it when the admin comes back
// to this step), prices it in the default list, and opens the catalog link
// the next step shares. A fresh workspace has neither list nor link, so
// both are made here.
func Store(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		form, err := r.Validate[productForm]()
		if err != nil {
			return err
		}
		tiers, err := form.tiers()
		if err != nil {
			return err
		}
		list, err := defaultList(r, access)
		if err != nil {
			return err
		}
		if err := saveProduct(r, access, form, tiers, list); err != nil {
			return err
		}
		return ensureLink(r, access, list)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("onboarding.link")
}

func saveProduct(ctx context.Context, access admin.Access, form productForm, tiers []tier, list models.PriceList) error {
	product, err := admin.Scoped[models.Product](access).OrderBy("id").First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	writes := catalogwrite.New(access.Workspace.ID)
	product, err = writes.SaveProduct(ctx, product, catalogwrite.ProductInput{
		SKU: form.SKU, Name: form.Name, StockStatus: models.InStock, Active: true,
	})
	if errors.Is(err, catalogwrite.ErrSKUInUse) {
		return admin.Invalid("sku", "Ya existe un producto con ese SKU.")
	}
	if err != nil {
		return err
	}
	inputs := make([]catalogwrite.TierInput, len(tiers))
	for i, t := range tiers {
		inputs[i] = t.input
	}
	saved, err := writes.SetTiers(ctx, product, inputs)
	if err != nil {
		return err
	}
	for i, t := range saved {
		if err := writes.SetPrice(ctx, list.ID, t.ID, &tiers[i].cents); err != nil {
			return err
		}
	}
	return nil
}

func defaultList(ctx context.Context, access admin.Access) (models.PriceList, error) {
	list, err := admin.Scoped[models.PriceList](access).WhereEq("is_default", true).First(ctx)
	if err == nil || !db.IsNotFound(err) {
		return list, err
	}
	list = models.PriceList{
		WorkspaceID: access.Workspace.ID, Name: "Lista general",
		Currency: access.Workspace.DefaultCurrency, ShowPrices: true, IsDefault: true,
	}
	return list, model.Create(ctx, &list)
}

func ensureLink(ctx context.Context, access admin.Access, list models.PriceList) error {
	exists, err := admin.Scoped[models.CatalogLink](access).Exists(ctx)
	if err != nil || exists {
		return err
	}
	link := models.CatalogLink{
		WorkspaceID: access.Workspace.ID, CreatedByMemberID: access.Member.ID, PriceListID: list.ID,
		Title: "Catálogo general", Scope: models.ScopeFull, Active: true,
	}
	return links.CreateWithToken(ctx, &link)
}

func tierPrices(ctx context.Context, access admin.Access, tiers []models.PackagingTier) (map[int64]int64, error) {
	prices := map[int64]int64{}
	list, err := admin.Scoped[models.PriceList](access).WhereEq("is_default", true).First(ctx)
	if db.IsNotFound(err) {
		return prices, nil
	}
	if err != nil {
		return nil, err
	}
	items, err := admin.Scoped[models.PriceListItem](access).WhereEq("price_list_id", list.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		prices[item.PackagingTierID] = item.UnitPriceCents
	}
	return prices, nil
}
