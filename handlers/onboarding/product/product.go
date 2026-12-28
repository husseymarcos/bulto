package product

import (
	"context"
	"errors"
	"math"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/handlers/admin"
	"app/handlers/onboarding"
	"app/httperr"
	"app/models"
	"app/pricelists"
	"app/setup"
)

// maxShippedErrors caps the errors shipped per import. FailedRows always
// carries the true count, and errors_json in the database stays complete:
// this trims only what the page carries.
const maxShippedErrors = 200

type productForm struct {
	Name      string `json:"name"`
	SKU       string `json:"sku"`
	UnitPrice string `json:"unit_price"`
	BoxUnits  *int64 `json:"box_units"`
	BoxPrice  string `json:"box_price"`
	PackUnits *int64 `json:"pack_units"`
	PackPrice string `json:"pack_price"`
}

func (f *productForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.SKU, rule.Required, rule.Max(255)),
		rule.Field(&f.UnitPrice, rule.Required),
		rule.Field(&f.BoxUnits, rule.Min(2), rule.Max(math.MaxInt32)),
		rule.Field(&f.PackUnits, rule.Min(2), rule.Max(math.MaxInt32)),
	)
}

// product reads the typed prices; the error names the field that is wrong.
func (f productForm) product() (setup.Product, error) {
	unit, err := typedPrice("unit_price", f.UnitPrice, "Poné el precio por unidad.")
	if err != nil {
		return setup.Product{}, err
	}
	box, err := typedPack("box", f.BoxUnits, f.BoxPrice)
	if err != nil {
		return setup.Product{}, err
	}
	pack, err := typedPack("pack", f.PackUnits, f.PackPrice)
	if err != nil {
		return setup.Product{}, err
	}
	return setup.Product{Name: f.Name, SKU: f.SKU, UnitCents: unit, Box: box, Pack: pack}, nil
}

// typedPack is an optional way to pack the product, nil when left blank.
func typedPack(field string, units *int64, price string) (*setup.Pack, error) {
	if units == nil && strings.TrimSpace(price) == "" {
		return nil, nil
	}
	if units == nil {
		return nil, httperr.Invalid(field+"_units", "Poné cuántas unidades trae este empaque.")
	}
	cents, err := typedPrice(field+"_price", price, "Poné el precio por unidad de este empaque.")
	if err != nil {
		return nil, err
	}
	return &setup.Pack{Units: *units, Cents: cents}, nil
}

func typedPrice(field, text, missing string) (*int64, error) {
	cents, present, err := pricelists.ParsePrice(text)
	if err != nil {
		return nil, httperr.Invalid(field, "Ingresá un precio válido, por ejemplo 1.234,56.")
	}
	if !present {
		return nil, httperr.Invalid(field, missing)
	}
	return &cents, nil
}

func Create(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	wizard := setup.For(access.Workspace, access.Member)
	props := inertia.Props{
		"workspace": access.Workspace,
		"product": inertia.Func(func(ctx context.Context) (any, error) {
			product, err := wizard.TypedProduct(ctx)
			if err != nil || product == nil {
				return nil, err
			}
			return product, nil
		}),
		"currency": inertia.Func(func(ctx context.Context) (any, error) {
			return wizard.Currency(ctx)
		}),
		"import": nil,
	}
	latest, err := admin.Scoped[models.CatalogImport](access).OrderByDesc("id").First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err == nil {
		if errs := latest.Errors.V; len(errs) > maxShippedErrors {
			latest.Errors.V = errs[:maxShippedErrors]
		}
		props["import"] = latest
	}
	return inertia.Render("Onboarding/Product", props)
}

// Store saves the typed product and moves on to the link that shares it.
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
		product, err := form.product()
		if err != nil {
			return err
		}
		err = setup.For(access.Workspace, access.Member).SaveProduct(r, product)
		if errors.Is(err, catalogwrite.ErrSKUInUse) {
			return httperr.Invalid("sku", "Ya existe un producto con ese SKU.")
		}
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("onboarding.link")
}
