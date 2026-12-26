package bootstrap

import (
	"go.laravel.com/web"

	"app/models"
)

// activeMemberResolver resolves the signed-in user's active membership in
// the route workspace once, right after the auth session middleware, and
// stashes the result (found or not-found) in the request context.
// admin.Resolve and the Inertia share props then read that stash instead
// of issuing a second identical SELECT. It runs per request only, and it
// never fails the request itself: the stashed error reaches handlers
// exactly as the direct query's would, mapped there.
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
	member, err := models.ActiveMember(r, user.ID, workspaceID)
	ctx := models.WithActiveMember(r.Context(), user.ID, workspaceID, member, err)
	return next(r.WithContext(ctx))
}
