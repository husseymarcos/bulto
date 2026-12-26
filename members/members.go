// Package members owns who belongs to a workspace: adding an existing
// account, changing its role or access, and removing it. A workspace always
// keeps one active admin, and a member with links or quotes stays on record.
//
// A Service never opens a transaction or takes the workspace lock itself:
// callers run its writes inside the transaction that already serializes
// workspace writes. Refusals are sentinel errors (matching with errors.Is);
// anything else is infrastructure and passes through as-is.
package members

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/phone"
	"app/models"
)

var (
	ErrNoAccount       = errors.New("members: no account has that email")
	ErrAlreadyMember   = errors.New("members: the account already belongs to this workspace")
	ErrInvalidWhatsapp = errors.New("members: not a WhatsApp number")
	ErrLastAdmin       = errors.New("members: the workspace needs an active admin")
	ErrHasHistory      = errors.New("members: the member has links or quotes")
)

// Input is what an admin decides about a member. A blank Whatsapp means none.
type Input struct {
	Role     models.Role
	Whatsapp *string
	Active   bool
}

// Service manages one workspace's members. Build one with New.
type Service struct {
	workspaceID int64
}

func New(workspaceID int64) Service {
	return Service{workspaceID: workspaceID}
}

// Add makes the account with this email a member.
func (s Service) Add(ctx context.Context, email string, in Input) error {
	// One read distinguishes all three outcomes: no row (no account), a row
	// without a membership, and a row already a member of this workspace.
	// users.email is unique, so the join yields at most one row.
	type accountRow struct {
		UserID   *int64 `db:"user_id"`
		MemberID *int64 `db:"member_id"`
	}
	rows, err := db.Table("users").
		LeftJoinOn("workspace_members", func(q *db.Query) *db.Query {
			return q.WhereColumn("workspace_members.user_id", "=", "users.id").
				WhereEq("workspace_members.workspace_id", s.workspaceID)
		}).
		Select("users.id as user_id", "workspace_members.id as member_id").
		WhereEq("users.email", email).
		Limit(1).
		Get[accountRow](ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return ErrNoAccount
	}
	if rows[0].MemberID != nil {
		return ErrAlreadyMember
	}
	whatsapp, err := parseWhatsapp(in.Whatsapp)
	if err != nil {
		return err
	}
	return model.Create(ctx, &models.WorkspaceMember{
		WorkspaceID: s.workspaceID, UserID: *rows[0].UserID, Role: in.Role,
		WhatsappNumber: whatsapp, Active: in.Active,
	})
}

// Change saves a member's role, number and access.
func (s Service) Change(ctx context.Context, member models.WorkspaceMember, in Input) error {
	if in.Role != models.RoleAdmin || !in.Active {
		if err := s.keepAdmin(ctx, member); err != nil {
			return err
		}
	}
	whatsapp, err := parseWhatsapp(in.Whatsapp)
	if err != nil {
		return err
	}
	return model.Update(ctx, &member, db.Values{
		"role": in.Role, "whatsapp_number": whatsapp, "active": in.Active,
	})
}

// Remove deletes a member who has left nothing behind.
func (s Service) Remove(ctx context.Context, member models.WorkspaceMember) error {
	if err := s.keepAdmin(ctx, member); err != nil {
		return err
	}
	links, err := model.Query[models.CatalogLink]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("created_by_member_id", member.ID).Exists(ctx)
	if err != nil {
		return err
	}
	quotes, err := model.Query[models.QuoteRequest]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("rep_member_id", member.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if links || quotes {
		return ErrHasHistory
	}
	return model.Delete(ctx, &member)
}

func (s Service) scoped() *model.Builder[models.WorkspaceMember] {
	return model.Query[models.WorkspaceMember]().WhereEq("workspace_id", s.workspaceID)
}

// keepAdmin refuses to lose the workspace's only active admin.
func (s Service) keepAdmin(ctx context.Context, member models.WorkspaceMember) error {
	if !member.Active || !member.IsAdmin() {
		return nil
	}
	another, err := s.scoped().WhereEq("active", true).WhereEq("role", models.RoleAdmin).
		WhereNe("id", member.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if !another {
		return ErrLastAdmin
	}
	return nil
}

func parseWhatsapp(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	parsed, present, err := phone.ParseOptional(*raw)
	if err != nil {
		return nil, ErrInvalidWhatsapp
	}
	if !present {
		return nil, nil
	}
	return new(parsed.Digits()), nil
}
