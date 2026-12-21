package welcome

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/referral"
)

func Show(r *web.Request) *web.Response {
	referral.Remember(r)
	return inertia.Render("Welcome", inertia.Props{})
}
