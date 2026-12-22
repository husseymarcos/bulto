package logo

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/workspacelogo"
)

type logoForm struct {
	Logo *web.Upload `json:"logo"`
}

func (f *logoForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Logo, rule.Required, rule.Image, rule.Max(10240)),
	)
}

// Store uploads or replaces the company logo. Only workspace admins
// may call it, and admin membership is re-verified inside the locked
// workspace transaction.
func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		form, err := r.Validate[logoForm]()
		if err != nil {
			return err
		}
		_, err = workspacelogo.Replace(r, workspace, form.Logo)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.settings.edit", "workspace", workspace.ID).With("status", "Logo guardado.")
}

// Destroy removes the company logo. Only workspace admins may call
// it, and admin membership is re-verified inside the locked workspace
// transaction.
func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		return workspacelogo.Remove(r, workspace)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.settings.edit", "workspace", workspace.ID).With("status", "Logo eliminado.")
}
