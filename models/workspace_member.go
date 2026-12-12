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
