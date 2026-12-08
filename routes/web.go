package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/members"
	"app/handlers/pricelists"
	"app/handlers/pricelists/prices"
	"app/handlers/products"
	"app/handlers/products/categories"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	route.Get("/admin", admin.Index).Name("admin.index")

	manage := route.Prefix("/admin/{workspace}").Name("admin.")
	manage.Get("/products", products.Index).Name("products.index")
	manage.Get("/products/create", products.Create)
	manage.Post("/products", products.Store)
	manage.Get("/products/{product}/edit", products.Edit)
	manage.Put("/products/{product}", products.Update)
	manage.Delete("/products/{product}", products.Destroy)

	manage.Get("/categories", categories.Index).Name("categories.index")
	manage.Post("/categories", categories.Store)
	manage.Get("/categories/{category}/edit", categories.Edit)
	manage.Put("/categories/{category}", categories.Update)
	manage.Delete("/categories/{category}", categories.Destroy)

	manage.Get("/price-lists", pricelists.Index).Name("price-lists.index")
	manage.Post("/price-lists", pricelists.Store)
	manage.Get("/price-lists/{list}/edit", pricelists.Edit)
	manage.Put("/price-lists/{list}", pricelists.Update)
	manage.Delete("/price-lists/{list}", pricelists.Destroy)
	manage.Get("/price-lists/{list}/prices", prices.Index).Name("prices.index")
	manage.Put("/price-lists/{list}/prices/{tier}", prices.Update)

	manage.Get("/members", members.Index).Name("members.index")
	manage.Post("/members", members.Store)
	manage.Get("/members/{member}/edit", members.Edit)
	manage.Put("/members/{member}", members.Update)
	manage.Delete("/members/{member}", members.Destroy)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
