package completion

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/onboarding"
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
	workspace := access.Workspace
	if err := model.Update(r, &workspace, db.Values{"onboarded_at": time.Now()}); err != nil {
		return web.Fail(err)
	}
	if form.Next == "imports" {
		return web.RedirectRoute("admin.imports.index", "workspace", workspace.ID)
	}
	return web.RedirectRoute("admin.dashboard", "workspace", workspace.ID)
}
