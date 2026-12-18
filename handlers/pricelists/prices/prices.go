package prices

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/models"
	"app/pricelists"
	"app/productimages"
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

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
	prices, err := pricelists.New(workspace.ID).ProductPrices(r, list.ID, productIDs)
	if err != nil {
		return web.Fail(err)
	}
	thumbs, err := productimages.New(access.Workspace.ID).FirstThumbs(r, productIDs)
	if err != nil {
		return web.Fail(err)
	}
	photos := make(map[int64]string, len(thumbs))
	for productID, url := range thumbs {
		photos[productID] = *url
	}
	return inertia.Render("Admin/Prices", inertia.Props{
		"workspace": workspace, "list": list, "products": products, "prices": prices, "photos": photos,
	})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
		cents, err := form.cents()
		if err != nil {
			return err
		}
		if err := pricelists.New(workspace.ID).SetPrice(r, list.ID, tier.ID, cents); err != nil {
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

// cents resolves the submitted price to exact minor units, or nil to
// clear the tier's price. Typed major-unit text goes through
// pricelists.ParsePrice (which also enforces the shared maximum);
// legacy exact cents are validated against the same rules. An
// explicit empty/null typed price clears the tier price.
func (f priceForm) cents() (*int64, error) {
	if typed, present := f.UnitPrice.Get(); present {
		if typed == nil {
			return nil, nil
		}
		parsed, hasPrice, err := pricelists.ParsePrice(*typed)
		if err != nil {
			return nil, httperr.Invalid("unit_price", "Ingresá un precio válido, por ejemplo 1.234,56.")
		}
		if !hasPrice {
			return nil, nil
		}
		return &parsed, nil
	}
	if legacy, present := f.UnitPriceCents.Get(); present {
		if legacy != nil {
			if err := pricelists.ValidateCents(*legacy); err != nil {
				return nil, httperr.Invalid("unit_price_cents", "Ingresá un precio válido, por ejemplo 1.234,56.")
			}
		}
		return legacy, nil
	}
	return nil, httperr.Invalid("unit_price", "Ingresá un precio o dejá el campo vacío para quitarlo.")
}
