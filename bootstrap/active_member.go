package bootstrap

import (
	"go.laravel.com/web"

	"app/models"
)

// activeMemberResolver resolves the route workspace and the signed-in
// user's active membership in it in one JOIN, right after the auth
// session middleware, and stashes both rows (found or not-found) in the
// request context. admin.Resolve and the Inertia share props then read
// that stash instead of issuing further lookups. It runs per request
// only, and it never fails the request itself: the stashed error reaches
// handlers exactly as the direct queries' would, mapped there.
type activeMemberResolver struct{}

func (activeMemberResolver) Handle(r *web.Request, next web.Next) *web.Response {
	// Check the route parameter before the signed-in user: routes
	// without one (login, the public catalog, the session-less beacon)
	// must neither query nor need an auth guard.
	workspaceID, err := r.PathInt("workspace")
	if err != nil {
		return next(r)
	}
	user := models.CurrentUser(r)
	if user == nil {
		return next(r)
	}
	workspace, member, err := models.ActiveWorkspaceMember(r, user.ID, workspaceID)
	ctx := models.WithActiveWorkspaceMember(r.Context(), user.ID, workspaceID, workspace, member, err)
	return next(r.WithContext(ctx))
}
