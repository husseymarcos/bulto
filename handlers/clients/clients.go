// Package clients serves the list of buyers who ordered from a workspace.
package clients

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/clients"
	"app/handlers/admin"
)

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	list, err := clients.List(r, access.Workspace.ID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Clients", inertia.Props{"workspace": access.Workspace, "clients": list})
}
