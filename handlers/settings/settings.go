package settings

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/workspacelogo"
)

// Edit renders the admin-only company settings page where workspace
// admins manage the company logo.
func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	logoURL, err := workspacelogo.URL(r, access.Workspace.LogoPath)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Settings", inertia.Props{
		"workspace": access.Workspace,
		"logo_url":  logoURL,
	})
}
