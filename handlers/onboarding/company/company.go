package company

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/companyprofile"
	"app/handlers/onboarding"
)

func Edit(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	return inertia.Render("Onboarding/Company", inertia.Props{
		"workspace": access.Workspace, "whatsapp_local": companyprofile.WhatsappLocal(access.Workspace),
	})
}

func Update(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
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
	return web.RedirectRoute("onboarding.product")
}
