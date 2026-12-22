// Package passwords replaces a forgotten password from an emailed link.
package passwords

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/passwordlink"
)

type Reset struct {
	Password string `json:"password"`
}

func (f *Reset) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Password,
			rule.Required.Message("Escribí tu contraseña."),
			rule.Min(8).Message("Usá 8 caracteres o más."),
			hash.Password.Message("Usá una contraseña más corta."),
		),
	)
}

func Edit(r *web.Request) *web.Response {
	user, err := passwordlink.User(r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return expired()
	}
	return inertia.Render("Auth/ResetPassword", inertia.Props{
		"email": user.Email, "action": r.URL.RequestURI(),
	})
}

// Update saves the new password and signs this device in; sessions carry a
// fingerprint of the old hash, so every other device is signed out.
func Update(r *web.Request) *web.Response {
	user, err := passwordlink.User(r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return expired()
	}
	form, err := r.Validate[Reset]()
	if err != nil {
		return web.Fail(err)
	}
	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	saved, err := replacePassword(r, user, hashed)
	if err != nil {
		return web.Fail(err)
	}
	if !saved {
		return expired()
	}

	if err := auth.Login(r, user, true); err != nil {
		return web.Fail(err)
	}
	return auth.RedirectIntendedRoute("dashboard").With("status", "Contraseña cambiada.")
}

// replacePassword reports false when another request spent the link first.
// Opening the emailed link also proves the address, so it counts as verified.
func replacePassword(ctx context.Context, user *models.User, hashed string) (bool, error) {
	values := db.Values{"password": hashed}
	if user.EmailVerifiedAt == nil {
		now := time.Now().UTC()
		values["email_verified_at"], user.EmailVerifiedAt = now, &now
	}
	changed, err := model.Query[models.User]().
		WhereEq("id", user.ID).WhereEq("password", user.Password).Update(ctx, values)
	if err != nil || changed == 0 {
		return false, err
	}
	user.Password = hashed
	return true, nil
}

func expired() *web.Response {
	return web.RedirectRoute("password.request").With("error", passwordlink.Expired)
}
