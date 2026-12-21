package link

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/onboarding"
	"app/models"
)

// Show is the wizard's last step: the catalog link the product step opened,
// ready to copy or send by WhatsApp.
func Show(r *web.Request) *web.Response {
	access, err := onboarding.Resolve(r)
	if err != nil {
		return onboarding.Fail(err)
	}
	link, err := admin.Scoped[models.CatalogLink](access).WhereEq("active", true).OrderBy("id").First(r)
	if db.IsNotFound(err) {
		return web.RedirectRoute("onboarding.product")
	}
	if err != nil {
		return web.Fail(err)
	}
	product, err := admin.Scoped[models.Product](access).OrderBy("id").First(r)
	if db.IsNotFound(err) {
		return web.RedirectRoute("onboarding.product")
	}
	if err != nil {
		return web.Fail(err)
	}
	url, err := urls.Route(r, "catalog.show", "token", link.Token)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Onboarding/Link", inertia.Props{
		"workspace": access.Workspace, "url": url, "product_name": product.Name,
	})
}
