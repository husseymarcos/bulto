package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleRep   Role = "rep"
)

type WorkspaceMember struct {
	ID             int64     `json:"id"`
	WorkspaceID    int64     `json:"workspace_id"`
	UserID         int64     `json:"user_id"`
	Role           Role      `json:"role"`
	WhatsappNumber *string   `json:"whatsapp_number"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	Workspace *Workspace `json:"workspace,omitzero" model:"belongs_to"`
	User      *User      `json:"user,omitzero" model:"belongs_to"`
}

func (m WorkspaceMember) IsAdmin() bool {
	return m.Role == RoleAdmin
}

// ActiveMember returns the user's active membership in a workspace. It returns
// a not-found error when the user is not an active member there.
func ActiveMember(ctx context.Context, userID, workspaceID int64) (WorkspaceMember, error) {
	return model.Query[WorkspaceMember]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("user_id", userID).
		WhereEq("active", true).
		First(ctx)
}

// activeMemberKey carries the one ActiveMember result resolved for a
// request. It lives only in that request's context, so membership changes
// are re-read on the next request and never leak across users or
// workspaces.
type activeMemberKey struct{}

type activeMemberStash struct {
	userID      int64
	workspaceID int64
	member      WorkspaceMember
	err         error
}

// WithActiveMember returns a context carrying member and err as the
// ActiveMember result for userID in workspaceID. The bootstrap middleware
// stashes the route-workspace lookup once per request; err is kept as
// returned (a not-found stays a not-found) so callers map it exactly as
// they would the direct query's.
func WithActiveMember(ctx context.Context, userID, workspaceID int64, member WorkspaceMember, err error) context.Context {
	return context.WithValue(ctx, activeMemberKey{}, activeMemberStash{
		userID:      userID,
		workspaceID: workspaceID,
		member:      member,
		err:         err,
	})
}

// ActiveMemberCached is ActiveMember served from the request's stash when
// one matches this user and workspace, and the direct query otherwise —
// routes without a workspace parameter (the setup wizard, whose workspace
// is found another way) and callers outside a request still query.
func ActiveMemberCached(ctx context.Context, userID, workspaceID int64) (WorkspaceMember, error) {
	if stash, ok := ctx.Value(activeMemberKey{}).(activeMemberStash); ok &&
		stash.userID == userID && stash.workspaceID == workspaceID {
		return stash.member, stash.err
	}
	return ActiveMember(ctx, userID, workspaceID)
}
