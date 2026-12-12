package pricelists

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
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

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	lists, err := admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/PriceLists", inertia.Props{"workspace": workspace, "lists": lists})
}

func Edit(r *web.Request) *web.Response {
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
	return inertia.Render("Admin/PriceLists", inertia.Props{"workspace": workspace, "list": list})
}

func Store(r *web.Request) *web.Response {
	return save(r, true)
}

func Update(r *web.Request) *web.Response {
	return save(r, false)
}

func Destroy(r *web.Request) *web.Response {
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
		inUse, err := admin.Scoped[models.CatalogLink](access).WhereEq("price_list_id", list.ID).Exists(r)
		if err != nil {
			return err
		}
		if inUse {
			return admin.Invalid("delete", "Un enlace del catálogo usa esta lista.")
		}
		return model.Delete(r, &list)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.price-lists.index", "workspace", workspace.ID).With("status", "Lista eliminada.")
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	var list models.PriceList
	err = access.Write(r, func(r *web.Request) error {
		list = models.PriceList{WorkspaceID: workspace.ID}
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
		if !creating && form.Currency != list.Currency {
			hasPrices, err := admin.Scoped[models.PriceListItem](access).WhereEq("price_list_id", list.ID).Exists(r)
			if err != nil {
				return err
			}
			if hasPrices {
				return admin.Invalid("currency", "Quitá los precios antes de cambiar la moneda de la lista.")
			}
		}
		if *form.IsDefault {
			_, err := admin.Scoped[models.PriceList](access).WhereEq("is_default", true).
				WhereNe("id", list.ID).Update(r, db.Values{"is_default": false})
			if err != nil {
				return err
			}
		}
		if creating {
			list.Name, list.Currency, list.ShowPrices, list.IsDefault = form.Name, form.Currency, *form.ShowPrices, *form.IsDefault
			return model.Create(r, &list)
		}
		return model.Update(r, &list, db.Values{
			"name": form.Name, "currency": form.Currency, "show_prices": *form.ShowPrices, "is_default": *form.IsDefault,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.prices.index", "workspace", workspace.ID, "list", list.ID).With("status", "Lista guardada.")
}
