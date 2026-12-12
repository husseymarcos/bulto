package prices

import (
	"errors"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	pricing "app/internal/catalog"
	"app/models"
)

// priceForm accepts the price in major units as typed ("266,80") and, for
// existing clients, the legacy exact cents. Major units are parsed to
// integer cents in Go; no floating-point money anywhere.
type priceForm struct {
	UnitPrice      validation.Sometimes[*string] `json:"unit_price"`
	UnitPriceCents validation.Sometimes[*int64]  `json:"unit_price_cents"`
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
	photos := make(map[int64]string, len(productIDs))
	if len(productIDs) > 0 {
		images, err := admin.Scoped[models.ProductImage](access).WhereIn("product_id", productIDs).
			OrderBy("sort_order").OrderBy("id").Limit(1).LimitPer("product_id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		disk := storage.Use("public")
		for _, image := range images {
			path := image.StoragePath
			if image.ThumbPath != nil && *image.ThumbPath != "" {
				path = *image.ThumbPath
			}
			url, err := disk.URL(r, path)
			if err != nil {
				return web.Fail(err)
			}
			photos[image.ProductID] = url
		}
	}
	prices := make(map[int64][]tierPrice)
	for _, tier := range tiers {
		prices[tier.ProductID] = append(prices[tier.ProductID], tierPrice{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, UnitPriceCents: amounts[tier.ID],
		})
	}
	return inertia.Render("Admin/Prices", inertia.Props{
		"workspace": workspace, "list": list, "products": products, "prices": prices, "photos": photos,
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
		form, err := r.Validate[priceForm]()
		if err != nil {
			return err
		}
		var cents *int64
		if typed, present := form.UnitPrice.Get(); present {
			// An explicit empty/null price clears the tier price.
			if typed != nil {
				parsed, hasPrice, err := pricing.ParsePriceText(*typed)
				if err != nil {
					return admin.Invalid("unit_price", "Ingresá un precio válido, por ejemplo 1.234,56.")
				}
				if hasPrice {
					cents = &parsed
				}
			}
		} else if legacy, present := form.UnitPriceCents.Get(); present {
			cents = legacy
		} else {
			return admin.Invalid("unit_price", "Ingresá un precio o dejá el campo vacío para quitarlo.")
		}
		if err := catalogwrite.New(workspace.ID).SetPrice(r, list.ID, tier.ID, cents); err != nil {
			if errors.Is(err, catalogwrite.ErrPriceListNotFound) || errors.Is(err, catalogwrite.ErrTierNotFound) {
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
