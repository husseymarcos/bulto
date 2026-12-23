package completion

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/onboarding"
	"app/setup"
)

// finish says where the admin goes once setup is over: the dashboard, or
// the importer when they'd rather bring their whole list.
type finish struct {
	Next string `json:"next"`
}

func (f *finish) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Next, rule.In("dashboard", "imports")))
}

// Store ends setup, whether the admin went through every step or left
// early. Either way they never see the wizard again.
func Store(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	form, err := r.Validate[finish]()
	if err != nil {
		return web.Fail(err)
	}
	if err := setup.For(access.Workspace, access.Member).Finish(r); err != nil {
		return web.Fail(err)
	}
	if form.Next == "imports" {
		return web.RedirectRoute("admin.imports.index", "workspace", access.Workspace.ID)
	}
	return web.RedirectRoute("admin.dashboard", "workspace", access.Workspace.ID)
}
