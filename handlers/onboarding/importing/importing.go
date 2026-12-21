// Package importing is the wizard's shortcut for admins who already keep
// their catalog in a spreadsheet: it replaces typing a first product.
package importing

import (
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/onboarding"
	"app/models"
	"app/pricelists"
	"app/sharelinks"
)

type importForm struct {
	File *web.Upload `json:"file"`
}

func (f *importForm) Rules() validation.Rules {
	return validation.For(f,
		catalogimport.Spreadsheet(&f.File),
	)
}

// Store imports the spreadsheet into the default price list and opens the
// catalog link the last step shares. The product step reports the outcome.
func Store(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	form, err := r.Validate[importForm]()
	if err != nil {
		return web.Fail(err)
	}
	var list models.PriceList
	err = access.Write(r, func(r *web.Request) error {
		list, err = pricelists.New(access.Workspace.ID).EnsureDefault(r, access.Workspace.DefaultCurrency)
		if err != nil {
			return err
		}
		_, err = sharelinks.New(access.Workspace.ID).EnsureDefault(r, access.Member.ID, list.ID)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := catalogimport.Start(r, access.Member, list.ID, form.File); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("onboarding.product")
}
