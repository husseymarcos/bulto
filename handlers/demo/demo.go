// Package demo serves the public sample catalog. The page carries its own
// products and never writes, so trying it needs neither an account nor a
// real wholesaler's link.
package demo

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	return inertia.Render("Demo", inertia.Props{})
}
