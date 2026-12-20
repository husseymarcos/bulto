package links

import (
	"context"
	"errors"

	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/models"
	"app/sharelinks"
)

// linkForm is the create/edit payload for a share link. Pin is a pointer so
// updates can tell "keep the current PIN" (null) from "set a new one"
// (non-empty); ClearPin removes it. ExpiresAt arrives as RFC 3339 from the
// page's datetime input conversion. The sharelinks module owns what the
// values mean; this handler only validates the shape and maps its errors.
type linkForm struct {
	Title       string           `json:"title"`
	ClientLabel *string          `json:"client_label"`
	PriceListID int64            `json:"price_list_id"`
	Scope       models.LinkScope `json:"scope"`
	ProductIDs  []int64          `json:"product_ids"`
	Pin         *string          `json:"pin"`
	ClearPin    *bool            `json:"clear_pin"`
	ExpiresAt   *string          `json:"expires_at"`
	Active      *bool            `json:"active"`
}

func (f *linkForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.ClientLabel, rule.Max(255)),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
		rule.Field(&f.Scope, rule.Required, rule.In(models.ScopeFull, models.ScopeCurated)),
		rule.Field(&f.Pin, rule.Min(4), hash.Password),
		rule.Field(&f.Active, rule.Required),
	)
}

func (f linkForm) input(memberID int64) sharelinks.Input {
	input := sharelinks.Input{
		Title: f.Title, ClientLabel: f.ClientLabel, PriceListID: f.PriceListID,
		Scope: f.Scope, ProductIDs: f.ProductIDs, Pin: f.Pin,
		ExpiresAt: f.ExpiresAt, Active: *f.Active, CreatedByMemberID: memberID,
	}
	if f.ClearPin != nil {
		input.ClearPin = *f.ClearPin
	}
	return input
}

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	pageNum := r.Page(30)
	loadLinks := inertia.Func(func(ctx context.Context) (any, error) {
		return access.Links().With("price_list").With("created_by_member").
			OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r.WithContext(ctx), pageNum)
	})
	return page(access, nil, loadLinks)
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	link, err := access.LinkFromRoute(r, "link")
	if err != nil {
		return web.Fail(err)
	}
	return page(access, &link, nil)
}

// Destroy revokes the link through the sharelinks module: it stays in the
// workspace (history and quote attribution survive) but buyers get a 404.
// The edit form can reactivate it.
func Destroy(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	links := sharelinks.New(workspace.ID)
	err = access.Transaction(r, func(r *web.Request) error {
		link, err := access.LinkFromRoute(r, "link")
		if err != nil {
			return err
		}
		return links.Revoke(r, link)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.links.index", "workspace", workspace.ID).With("status", "Enlace revocado.")
}

func Store(r *web.Request) *web.Response {
	return save(r, true)
}

func Update(r *web.Request) *web.Response {
	return save(r, false)
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	links := sharelinks.New(workspace.ID)
	err = access.Transaction(r, func(r *web.Request) error {
		var link models.CatalogLink
		if !creating {
			existing, err := access.LinkFromRoute(r, "link")
			if err != nil {
				return err
			}
			link = existing
		}
		form, err := r.Validate[linkForm]()
		if err != nil {
			return err
		}
		input := form.input(access.Member.ID)
		if creating {
			_, err = links.Create(r, input)
		} else {
			_, err = links.Update(r, link, input)
		}
		if err != nil {
			return invalidFor(err)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.links.index", "workspace", workspace.ID).With("status", "Enlace guardado.")
}

// invalidFor maps sharelinks rule failures onto the form field the member
// must fix. Anything else passes through as-is.
func invalidFor(err error) error {
	switch {
	case errors.Is(err, sharelinks.ErrPriceListNotFound):
		return httperr.Invalid("price_list_id", "Elegí una lista de precios de esta empresa.")
	case errors.Is(err, sharelinks.ErrInvalidExpiry):
		return httperr.Invalid("expires_at", "Ingresá una fecha de vencimiento válida y futura.")
	case errors.Is(err, sharelinks.ErrPicksOutOfRange):
		return httperr.Invalid("product_ids", "Elegí entre 5 y 20 productos para la selección.")
	case errors.Is(err, sharelinks.ErrPicksUnavailable):
		return httperr.Invalid("product_ids", "Todos los productos deben estar activos en esta empresa.")
	}
	return err
}

// pickerProduct is the product-picker row the page renders: identity,
// label, and code only. Selecting just these columns keeps long
// descriptions and timestamps out of a payload that can hold thousands
// of products.
type pickerProduct struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

func loadPickerProducts(access admin.Access) func(context.Context) ([]pickerProduct, error) {
	return func(ctx context.Context) ([]pickerProduct, error) {
		return admin.Scoped[models.Product](access).WhereEq("active", true).
			OrderBy("name").OrderBy("id").Select("id", "name", "sku").Get[pickerProduct](ctx)
	}
}

func page(access admin.Access, link *models.CatalogLink, links inertia.Func) *web.Response {
	workspace := access.Workspace
	loadLists := inertia.Func(func(ctx context.Context) (any, error) {
		return admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(ctx)
	})
	props := inertia.Props{
		"workspace": workspace,
		"lists":     loadLists,
	}
	if link != nil && link.Scope == models.ScopeCurated {
		props["products"] = inertia.Func(func(ctx context.Context) (any, error) {
			return loadPickerProducts(access)(ctx)
		})
	} else {
		props["products"] = inertia.Optional(loadPickerProducts(access))
	}
	if links != nil {
		props["links"] = links
	}
	if link != nil {
		props["link"] = *link
		props["link_has_pin"] = link.PinHash != nil
		props["link_product_ids"] = inertia.Func(func(ctx context.Context) (any, error) {
			return sharelinks.New(workspace.ID).Picks(ctx, link.ID)
		})
	}
	return inertia.Render("Admin/Links", props)
}
