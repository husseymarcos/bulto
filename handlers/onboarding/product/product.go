package product

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/handlers/onboarding"
	"app/httperr"
	pricing "app/internal/catalog"
	"app/models"
	"app/sharelinks"
)

// productForm is the wizard's one product, sold by the unit and optionally
// by the box and the bulk pack. Prices arrive as major-unit text as typed
// ("1.234,56") and are parsed to integer cents solely by
// pricing.ParsePriceText, matching handlers/pricelists/prices. Empty or
// absent optional prices mean the tier was not asked for.
type productForm struct {
	Name      string `json:"name"`
	SKU       string `json:"sku"`
	UnitPrice string `json:"unit_price"`
	BoxUnits  *int64 `json:"box_units"`
	BoxPrice  string `json:"box_price"`
	PackUnits *int64 `json:"pack_units"`
	PackPrice string `json:"pack_price"`
}

const maxCents = 1_000_000_000_000

func (f *productForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.SKU, rule.Required, rule.Max(255)),
		rule.Field(&f.UnitPrice, rule.Required),
		rule.Field(&f.BoxUnits, rule.Min(2), rule.Max(math.MaxInt32)),
		rule.Field(&f.PackUnits, rule.Min(2), rule.Max(math.MaxInt32)),
	)
}

// wizardPrice parses one typed major-unit price to cents. It reports
// present=false for blank text so optional tiers can tell "not asked for"
// apart from an asked-for price.
func wizardPrice(text string) (cents int64, present bool, err error) {
	cents, present, err = pricing.ParsePriceText(text)
	if err != nil || !present {
		return 0, present, err
	}
	if cents > maxCents {
		return 0, true, fmt.Errorf("price over maximum")
	}
	return cents, true, nil
}

// tier is one packaging tier the form asks for, with its price.
type tier struct {
	input catalogwrite.TierInput
	cents int64
}

func (f productForm) tiers() ([]tier, error) {
	unitCents, present, err := wizardPrice(f.UnitPrice)
	if err != nil {
		return nil, httperr.Invalid("unit_price", "Ingresá un precio válido, por ejemplo 1.234,56.")
	}
	if !present {
		return nil, httperr.Invalid("unit_price", "Poné el precio por unidad.")
	}
	tiers := []tier{{catalogwrite.TierInput{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, unitCents}}
	for _, pack := range []struct {
		name, field string
		units       *int64
		price       string
	}{
		{"Caja", "box", f.BoxUnits, f.BoxPrice},
		{"Bulto", "pack", f.PackUnits, f.PackPrice},
	} {
		pricePresent := strings.TrimSpace(pack.price) != ""
		if pack.units == nil && !pricePresent {
			continue
		}
		if pack.units == nil {
			return nil, httperr.Invalid(pack.field+"_units", "Poné cuántas unidades trae este empaque.")
		}
		if !pricePresent {
			return nil, httperr.Invalid(pack.field+"_price", "Poné el precio por unidad de este empaque.")
		}
		cents, _, err := wizardPrice(pack.price)
		if err != nil {
			return nil, httperr.Invalid(pack.field+"_price", "Ingresá un precio válido, por ejemplo 1.234,56.")
		}
		tiers = append(tiers, tier{catalogwrite.TierInput{
			Label: fmt.Sprintf("%s x%d", pack.name, *pack.units), UnitsPerPack: *pack.units, MinPacks: 1,
		}, cents})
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
		return httperr.Invalid("sku", "Ya existe un producto con ese SKU.")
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
	_, err := sharelinks.New(access.Workspace.ID).EnsureDefault(ctx, access.Member.ID, list.ID)
	return err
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
