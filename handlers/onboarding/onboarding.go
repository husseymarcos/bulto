// Package onboarding is the setup wizard a new admin goes through after
// verifying their email: company details, a first product, and the catalog
// link to share. It works on the one workspace the user is still setting
// up, so its URLs (/bienvenida/...) carry no workspace ID.
package onboarding

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

// ErrDone means the user has no workspace left to set up.
var ErrDone = errors.New("onboarding: no workspace left to set up")

// Resolve finds the first workspace the signed-in user administers that
// hasn't finished setup.
func Resolve(r *web.Request) (admin.Access, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return admin.Access{}, auth.Deny("Iniciá sesión para continuar.")
	}
	workspace, member, err := models.FirstPendingOnboarding(r, user.ID)
	if db.IsNotFound(err) {
		return admin.Access{}, ErrDone
	}
	if err != nil {
		return admin.Access{}, err
	}
	// Wizard routes carry no {workspace} parameter, so middleware never
	// stashed this membership; seed the stash with the JOIN's result so
	// admin.For serves it instead of querying again.
	ctx := models.WithActiveWorkspaceMember(r.Context(), user.ID, workspace.ID, workspace, member, nil)
	return admin.For(r.WithContext(ctx), workspace)
}

// Fail answers a Resolve error: a finished user goes to the admin instead
// of seeing an error.
func Fail(err error) *web.Response {
	if errors.Is(err, ErrDone) {
		return web.RedirectRoute("dashboard")
	}
	return web.Fail(err)
}

func Show(r *web.Request) *web.Response {
	return web.RedirectRoute("onboarding.company")
}
