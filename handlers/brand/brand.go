// Package brand serves the page where an admin sets how the company looks
// to its buyers.
package brand

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/companylogo"
	"app/handlers/admin"
	"app/httperr"
)

type brandForm struct {
	Logo *web.Upload `json:"logo"`
}

func (f *brandForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Logo, rule.Required, rule.Image, rule.Max(10240)))
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	logo, err := companylogo.For(r, access.Workspace)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Brand", inertia.Props{"workspace": access.Workspace, "logo": logo})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[brandForm]()
	if err != nil {
		return web.Fail(err)
	}
	logo, err := companylogo.Prepare(form.Logo)
	if errors.Is(err, companylogo.ErrUnusable) {
		return web.Fail(httperr.Invalid("logo", "No pudimos leer esa imagen."))
	}
	if err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		return companylogo.Save(r, access.Workspace.ID, logo)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.brand.edit", "workspace", access.Workspace.ID).
		With("status", "Logo guardado. Tus compradores ya lo ven.")
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		return companylogo.Remove(r, access.Workspace.ID)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.brand.edit", "workspace", access.Workspace.ID).With("status", "Logo eliminado.")
}
