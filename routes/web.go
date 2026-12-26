package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/analytics"
	"app/handlers/brand"
	"app/handlers/catalog"
	catalogdescriptions "app/handlers/catalog/descriptions"
	buyerquotes "app/handlers/catalog/quotes"
	"app/handlers/clients"
	admincompany "app/handlers/company"
	"app/handlers/dashboard"
	"app/handlers/demo"
	"app/handlers/designsystem"
	"app/handlers/feedback"
	"app/handlers/imports"
	"app/handlers/imports/reviews"
	"app/handlers/links"
	"app/handlers/members"
	"app/handlers/onboarding"
	"app/handlers/onboarding/company"
	"app/handlers/onboarding/completion"
	"app/handlers/onboarding/importing"
	"app/handlers/onboarding/link"
	"app/handlers/onboarding/product"
	"app/handlers/partnerinvites"
	"app/handlers/passwords"
	passwordlinks "app/handlers/passwords/links"
	"app/handlers/pricebook"
	"app/handlers/pricelists"
	"app/handlers/pricelists/prices"
	"app/handlers/products"
	"app/handlers/products/categories"
	"app/handlers/products/photos"
	"app/handlers/quotes"
	"app/handlers/registrations"
	"app/handlers/sessions"
	"app/handlers/verification"
	"app/handlers/welcome"
	"app/models"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	route.Get("/demo", demo.Show).Name("demo")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store).Middleware(middleware.ThrottlePerMinute(20))
		route.Get("/register", registrations.Create).Name("register")
		route.Post("/register", registrations.Store).Middleware(middleware.ThrottlePerMinute(10))

		route.Get("/forgot-password", passwordlinks.Create).Name("password.request")
		route.Post("/forgot-password", passwordlinks.Store).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("password-email"))
		route.Get("/reset-password/{user}/{fingerprint}", passwords.Edit).Name("password.replace")
		route.Post("/reset-password/{user}/{fingerprint}", passwords.Update).
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("password-reset"))
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")

		route.Get("/email/verify", verification.Notice).Name("verification.notice")
		route.Post("/email/verification-notification", verification.Resend).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-resend"))
		route.Get("/email/verify/{id}/{hash}", verification.Verify).Name("verification.verify").
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-verify"))
	})

	route.Middleware(auth.Authenticate{}, auth.RequireVerifiedEmail{}).Group(func(route *routing.Router) {
		route.Get("/admin", admin.Index).Name("dashboard")
		route.Get("/admin/ui", designsystem.Show).Name("design-system")
		route.Post("/admin/feedback", feedback.Store).Name("feedback.store").
			Middleware(middleware.ThrottlePerMinute(10).WithBucket("feedback-store"))

		route.Get("/invitaciones/liquida", partnerinvites.Show).Name("partner-invite.show")
		route.Delete("/invitaciones/liquida", partnerinvites.Destroy)

		route.Get("/bienvenida", onboarding.Show).Name("onboarding")
		route.Get("/bienvenida/empresa", company.Edit).Name("onboarding.company")
		route.Put("/bienvenida/empresa", company.Update)
		route.Get("/bienvenida/producto", product.Create).Name("onboarding.product")
		route.Post("/bienvenida/producto", product.Store)
		route.Post("/bienvenida/importar", importing.Store).Name("onboarding.import")
		route.Get("/bienvenida/enlace", link.Show).Name("onboarding.link")
		route.Post("/bienvenida/listo", completion.Store).Name("onboarding.completion")

		manage := route.Prefix("/admin/{workspace}").Name("admin.")
		manage.Get("", dashboard.Show).Name("dashboard")
		manage.Get("/products", products.Index).Name("products.index")
		manage.Get("/products/create", products.Create)
		manage.Post("/products", products.Store)
		manage.Get("/products/{product}/edit", products.Edit).Name("products.edit")
		manage.Put("/products/{product}", products.Update)
		manage.Delete("/products/{product}", products.Destroy)

		manage.Get("/photos", photos.Index).Name("photos.index")
		manage.Post("/photos/{product}", photos.Store)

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

		manage.Get("/price-book", pricebook.Index).Name("price-book.index")

		manage.Get("/members", members.Index).Name("members.index")
		manage.Post("/members", members.Store)
		manage.Get("/members/{member}/edit", members.Edit)
		manage.Put("/members/{member}", members.Update)
		manage.Delete("/members/{member}", members.Destroy)

		manage.Get("/brand", brand.Edit).Name("brand.edit")
		manage.Put("/brand", brand.Update).
			Middleware(middleware.ThrottlePerMinute(20).WithBucket("brand-update"))
		manage.Delete("/brand", brand.Destroy)

		manage.Get("/clients", clients.Index).Name("clients.index")

		manage.Get("/company", admincompany.Edit).Name("company.edit")
		manage.Put("/company", admincompany.Update)

		manage.Get("/imports", imports.Index).Name("imports.index")
		manage.Post("/imports", imports.Store)
		manage.Post("/import-reviews", reviews.Store)
		manage.Get("/import-reviews/{review}", reviews.Show).Name("import-reviews.show")
		manage.Delete("/import-reviews/{review}", reviews.Destroy)

		manage.Get("/links", links.Index).Name("links.index")
		manage.Post("/links", links.Store)
		manage.Get("/links/{link}/edit", links.Edit)
		manage.Put("/links/{link}", links.Update)
		manage.Delete("/links/{link}", links.Destroy)

		manage.Get("/quotes", quotes.Index).Name("quotes.index")
		manage.Put("/quotes/{quote}", quotes.Update)

		manage.Get("/analytics", analytics.Index).Name("analytics.index")
	})

	route.Get("/c/{token}", catalog.Show).Name("catalog.show")
	route.Post("/c/{token}/unlock", catalog.Unlock).Name("catalog.unlock").
		Middleware(middleware.ThrottlePerMinute(10))
	route.Get("/c/{token}/descriptions", catalogdescriptions.Index).Name("catalog.descriptions").
		Middleware(middleware.ThrottlePerMinute(20))
	route.Get("/c/{token}/descriptions/{product}", catalogdescriptions.Show).Name("catalog.descriptions.show").
		Middleware(middleware.ThrottlePerMinute(120))
	route.Post("/c/{token}/quotes", buyerquotes.Store).Name("catalog.quotes.store").
		Middleware(middleware.ThrottlePerMinute(10))
	// The beacon runs without a session: StartSession ages flash data on
	// every request, so a beacon landing between a quote POST and its
	// redirect would consume the flashed WhatsApp receipt. Cookie
	// encryption stays so the buyer-session and unlock cookies decrypt.
	route.Post("/c/{token}/events", catalog.RecordEvent).Name("catalog.events.store").
		Middleware(middleware.ThrottlePerMinute(120)).
		Without(middleware.StartSession{}, middleware.ValidateCSRFToken{},
			auth.Session[models.User]{}, inertia.Middleware{})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
