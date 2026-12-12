// Package onboarding is the setup wizard a new admin goes through after
// verifying their email: company details, a first product, and the catalog
// link to share. It works on the one workspace the user is still setting
// up, so its URLs (/bienvenida/...) carry no workspace ID.
package onboarding

import (
	"errors"

	"go.laravel.com/model"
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
	memberships, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).WhereEq("active", true).WhereEq("role", models.RoleAdmin).
		With("workspace").OrderBy("id").Get(r)
	if err != nil {
		return admin.Access{}, err
	}
	for _, membership := range memberships {
		if membership.Workspace != nil && membership.Workspace.OnboardedAt == nil {
			return admin.For(r, *membership.Workspace)
		}
	}
	return admin.Access{}, ErrDone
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
