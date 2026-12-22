// Package companyprofile owns the basic data of a workspace: its name, the
// WhatsApp number that takes orders, and its currency. The setup wizard and
// the admin's Empresa page edit it through the same form.
package companyprofile

import (
	"context"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/httperr"
	"app/internal/phone"
	"app/models"
)

type Form struct {
	Name            string          `json:"name"`
	Whatsapp        *string         `json:"whatsapp"`
	DefaultCurrency models.Currency `json:"default_currency"`
}

func (f *Form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Whatsapp, rule.Max(32)),
		rule.Field(&f.DefaultCurrency, rule.Required, rule.In(models.ARS, models.USD)),
	)
}

// WhatsappLocal is the workspace's number as its owner would type it, ""
// when it has none.
func WhatsappLocal(workspace models.Workspace) string {
	if workspace.WhatsappDefault == nil {
		return ""
	}
	if parsed, err := phone.Parse(*workspace.WhatsappDefault); err == nil {
		return parsed.Local()
	}
	return *workspace.WhatsappDefault
}

// Save writes a validated form. A blank WhatsApp clears the number; one
// that is not Argentine is a validation error.
func Save(ctx context.Context, workspace models.Workspace, form Form) error {
	var whatsapp *string
	if form.Whatsapp != nil && strings.TrimSpace(*form.Whatsapp) != "" {
		parsed, err := phone.ParseAR(*form.Whatsapp)
		if err != nil {
			return httperr.Invalid("whatsapp", "Ingresá el número con código de área, por ejemplo 11 5555 0142.")
		}
		whatsapp = new(parsed.Digits())
	}
	return model.Update(ctx, &workspace, db.Values{
		"name": form.Name, "whatsapp_default": whatsapp, "default_currency": form.DefaultCurrency,
	})
}
