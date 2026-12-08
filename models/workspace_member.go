package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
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

func ViewWorkspaceMember(member *WorkspaceMember) auth.Ability[User] {
	return adminOrMember(member.WorkspaceID, member.ID)
}

func CreateWorkspaceMember(workspace *Workspace) auth.Ability[User] {
	return adminOf(workspace.ID)
}

func UpdateWorkspaceMember(member *WorkspaceMember) auth.Ability[User] {
	return adminOf(member.WorkspaceID)
}

func DeleteWorkspaceMember(member *WorkspaceMember) auth.Ability[User] {
	return adminOf(member.WorkspaceID)
}

// Records in another workspace answer 404 rather than 403 so tenants can't
// probe for each other's IDs.
func activeMemberOrDeny(ctx context.Context, user *User, workspaceID int64) (WorkspaceMember, error) {
	member, err := ActiveMember(ctx, user.ID, workspaceID)
	if db.IsNotFound(err) {
		return member, auth.DenyAsNotFound()
	}

	return member, err
}

func memberOf(workspaceID int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		_, err := activeMemberOrDeny(ctx, user, workspaceID)
		return err
	}
}

func adminOf(workspaceID int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		member, err := activeMemberOrDeny(ctx, user, workspaceID)
		if err != nil {
			return err
		}
		if !member.IsAdmin() {
			return auth.Deny("Only workspace admins can do this.")
		}

		return nil
	}
}

// adminOrMember allows workspace admins and the one member who owns the
// record. Reps get a 404 for other reps' records, which stay invisible to them.
func adminOrMember(workspaceID, ownerMemberID int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		member, err := activeMemberOrDeny(ctx, user, workspaceID)
		if err != nil {
			return err
		}
		if !member.IsAdmin() && member.ID != ownerMemberID {
			return auth.DenyAsNotFound()
		}

		return nil
	}
}
