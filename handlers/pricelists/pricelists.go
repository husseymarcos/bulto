package pricelists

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
	domain "app/pricelists"
)

type listForm struct {
	Name       string          `json:"name"`
	Currency   models.Currency `json:"currency"`
	ShowPrices *bool           `json:"show_prices"`
	IsDefault  *bool           `json:"is_default"`
}

func (f *listForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Currency, rule.Required, rule.In(models.USD, models.ARS)),
		rule.Field(&f.ShowPrices, rule.Required),
		rule.Field(&f.IsDefault, rule.Required),
	)
}

func (f listForm) input() domain.Input {
	return domain.Input{
		Name: f.Name, Currency: f.Currency,
		ShowPrices: *f.ShowPrices, IsDefault: *f.IsDefault,
	}
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	lists, err := domain.New(workspace.ID).Register(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/PriceLists", inertia.Props{"workspace": workspace, "lists": lists})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	list, err := admin.ScopedRoute[models.PriceList](access, r, "list")
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/PriceLists", inertia.Props{"workspace": workspace, "list": list})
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
	err = access.Write(r, func(r *web.Request) error {
		list, err := admin.ScopedRoute[models.PriceList](access, r, "list")
		if err != nil {
			return err
		}
		if err := domain.New(workspace.ID).Delete(r, list); err != nil {
			if errors.Is(err, domain.ErrInUse) {
				return httperr.Invalid("delete", "Un enlace del catálogo usa esta lista.")
			}
			if errors.Is(err, domain.ErrListNotFound) {
				return auth.DenyAsNotFound()
			}
			return err
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.price-lists.index", "workspace", workspace.ID).With("status", "Lista eliminada.")
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	lists := domain.New(workspace.ID)
	var list models.PriceList
	err = access.Write(r, func(r *web.Request) error {
		if !creating {
			existing, err := admin.ScopedRoute[models.PriceList](access, r, "list")
			if err != nil {
				return err
			}
			list = existing
		}
		form, err := r.Validate[listForm]()
		if err != nil {
			return err
		}
		if creating {
			list, err = lists.Create(r, form.input())
		} else {
			list, err = lists.Update(r, list, form.input())
		}
		if err != nil {
			return invalidFor(err)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.prices.index", "workspace", workspace.ID, "list", list.ID).With("status", "Lista guardada.")
}

// invalidFor maps pricelist rule failures onto the form field the
// admin must fix. Anything else passes through as-is.
func invalidFor(err error) error {
	switch {
	case errors.Is(err, domain.ErrCurrencyLocked):
		return httperr.Invalid("currency", "Quitá los precios antes de cambiar la moneda de la lista.")
	case errors.Is(err, domain.ErrListNotFound):
		return auth.DenyAsNotFound()
	}
	return err
}
