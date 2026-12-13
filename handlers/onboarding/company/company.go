package company

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/onboarding"
	pricing "app/internal/catalog"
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
	return inertia.Render("Onboarding/Company", inertia.Props{"workspace": access.Workspace})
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
			normalized, err := pricing.NormalizeARPhone(*form.Whatsapp)
			if err != nil {
				return admin.Invalid("whatsapp", "Ingresá el número con código de área, por ejemplo 11 5555 0142.")
			}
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
