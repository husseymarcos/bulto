package prices

import (
	"context"
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/products"
	"app/httperr"
	"app/models"
	"app/pricelists"
	"app/productimages"
)

// priceForm accepts one price, per unit or for the whole pack, in major units
// as typed ("266,80"). Major
// units are parsed to integer cents in Go; no floating-point money anywhere.
type priceForm struct {
	UnitPrice validation.Sometimes[*string] `json:"unit_price"`
	PackPrice validation.Sometimes[*string] `json:"pack_price"`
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
	search, products, err := products.Page(r, access, admin.Scoped[models.Product](access))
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
		"workspace": workspace, "list": list, "products": products, "prices": prices, "photos": photos, "search": search,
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
