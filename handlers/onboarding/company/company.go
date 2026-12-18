package company

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/onboarding"
	"app/httperr"
	"app/internal/phone"
	"app/models"
)

type companyForm struct {
	Name            string          `json:"name"`
	Whatsapp        *string         `json:"whatsapp"`
	DefaultCurrency models.Currency `json:"default_currency"`
}

func (f *companyForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Whatsapp, rule.Max(32)),
		rule.Field(&f.DefaultCurrency, rule.Required, rule.In(models.ARS, models.USD)),
	)
}

func Edit(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	// whatsapp_local is the stored number in the national form the
	// +54-prefixed input expects, so the page never has to invert the
	// canonical 549 rule itself.
	whatsappLocal := ""
	if access.Workspace.WhatsappDefault != nil {
		if parsed, err := phone.Parse(*access.Workspace.WhatsappDefault); err == nil {
			whatsappLocal = parsed.Local()
		} else {
			whatsappLocal = *access.Workspace.WhatsappDefault
		}
	}
	return inertia.Render("Onboarding/Company", inertia.Props{
		"workspace": access.Workspace, "whatsapp_local": whatsappLocal,
	})
}

func Update(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		form, err := r.Validate[companyForm]()
		if err != nil {
			return err
		}
		var whatsapp *string
		if form.Whatsapp != nil && strings.TrimSpace(*form.Whatsapp) != "" {
			// AR-only on purpose: this +54 field is the workspace
			// default, unlike rep/buyer numbers which may be foreign.
			parsed, err := phone.ParseAR(*form.Whatsapp)
			if err != nil {
				return httperr.Invalid("whatsapp", "Ingresá el número con código de área, por ejemplo 11 5555 0142.")
			}
			normalized := parsed.Digits()
			whatsapp = &normalized
		}
		workspace := access.Workspace
		return model.Update(r, &workspace, db.Values{
			"name": form.Name, "whatsapp_default": whatsapp, "default_currency": form.DefaultCurrency,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("onboarding.product")
}
