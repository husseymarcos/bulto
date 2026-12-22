// Package links asks for the email that replaces a forgotten password.
package links

import (
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/mails"
	"app/models"
	"app/passwordlink"
)

type Forgot struct {
	Email string `json:"email" transform:"lowercase"`
}

func (f *Forgot) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email,
			rule.Required.Message("Escribí tu email."),
			rule.Email.Message("Revisá el email, parece incompleto."),
		),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/ForgotPassword", inertia.Props{
		"sent_to": r.Session().Get("sent_to"),
		"error":   r.Session().Get("error"),
	})
}

// Store answers the same whether or not the email has an account, and
// mails each address at most once a minute.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Forgot]()
	if err != nil {
		return web.Fail(err)
	}
	sent := web.RedirectRoute("password.request").With("sent_to", form.Email)

	limit, key := rate.PerMinute(1), "password-email:"+form.Email
	if _, err := rate.Check(r, key, limit); err != nil {
		if _, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return sent
		}
		return web.Fail(err)
	}
	if err := rate.Hit(r, key, limit); err != nil {
		return web.Fail(err)
	}

	user, err := model.Query[models.User]().WhereEq("email", form.Email).First(r)
	if db.IsNotFound(err) {
		return sent
	}
	if err != nil {
		return web.Fail(err)
	}
	link, err := passwordlink.URL(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if err := mails.SendResetLink(r, user, link); err != nil {
		return web.Fail(err)
	}
	return sent
}
