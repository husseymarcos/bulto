// Package company serves the page where an admin edits the company's logo
// and basic data after the setup wizard. The logo is saved by handlers/brand.
package company

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/companylogo"
	"app/companyprofile"
	"app/handlers/admin"
)

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	logo, err := companylogo.For(r, access.Workspace)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Company", inertia.Props{
		"workspace": access.Workspace, "logo": logo,
		"whatsapp_local": companyprofile.WhatsappLocal(access.Workspace),
	})
}

func Update(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		form, err := r.Validate[companyprofile.Form]()
		if err != nil {
			return err
		}
		return companyprofile.Save(r, access.Workspace, form)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.company.edit", "workspace", access.Workspace.ID).
		With("status", "Datos de la empresa guardados.")
}
