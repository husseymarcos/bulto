package link

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/handlers/onboarding"
	"app/setup"
)

// Show is the wizard's last step: the catalog link the product step opened,
// ready to copy or send by WhatsApp.
func Show(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	var share setup.Share
	err = access.Write(r, func(r *web.Request) error {
		share, err = setup.For(access.Workspace, access.Member).Share(r)
		return err
	})
	if errors.Is(err, setup.ErrNothingToShare) {
		return web.RedirectRoute("onboarding.product")
	}
	if err != nil {
		return web.Fail(err)
	}
	url, err := urls.Route(r, "catalog.show", "token", share.Token)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Onboarding/Link", inertia.Props{
		"workspace": access.Workspace, "url": url, "product_name": share.ProductName,
	})
}
