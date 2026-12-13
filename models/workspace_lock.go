package models

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// ErrMemberNotActive reports that no active membership matches: the member
// is gone, belongs to another workspace, or was deactivated.
var ErrMemberNotActive = errors.New("models: not an active member of this workspace")

// ErrMemberNotAdmin reports that an active member is not a workspace admin.
var ErrMemberNotAdmin = errors.New("models: member is not an admin of this workspace")

// RequireActiveAdminByUser returns the user's active admin membership in a
// workspace, refusing inactive or missing memberships with
// ErrMemberNotActive and reps with ErrMemberNotAdmin.
func RequireActiveAdminByUser(ctx context.Context, userID, workspaceID int64) (WorkspaceMember, error) {
	return requireActiveAdmin(ActiveMember(ctx, userID, workspaceID))
}

// RequireActiveAdminByMemberID is RequireActiveAdminByUser for callers that
// hold a member ID instead of a user ID, such as queued jobs.
func RequireActiveAdminByMemberID(ctx context.Context, memberID, workspaceID int64) (WorkspaceMember, error) {
	member, err := model.Query[WorkspaceMember]().
		WhereEq("id", memberID).WhereEq("workspace_id", workspaceID).
		WhereEq("active", true).First(ctx)
	return requireActiveAdmin(member, err)
}

func requireActiveAdmin(member WorkspaceMember, err error) (WorkspaceMember, error) {
	if db.IsNotFound(err) {
		return WorkspaceMember{}, ErrMemberNotActive
	}
	if err != nil {
		return WorkspaceMember{}, err
	}
	if !member.IsAdmin() {
		return WorkspaceMember{}, ErrMemberNotAdmin
	}
	return member, nil
}

// WithWorkspaceAdminByUser runs apply in a transaction that holds the
// workspace row lock and re-verifies the user is still an active admin
// inside it, so a role change that landed after the caller resolved
// access still refuses. A demoted or deactivated member never reaches
// apply, and the transaction rolls back.
func WithWorkspaceAdminByUser(ctx context.Context, userID, workspaceID int64, apply func(context.Context, WorkspaceMember) error) error {
	return withWorkspaceAdminLock(ctx, workspaceID, func(tx context.Context) (WorkspaceMember, error) {
		return RequireActiveAdminByUser(tx, userID, workspaceID)
	}, apply)
}

// WithWorkspaceAdminByMemberID is WithWorkspaceAdminByUser for callers
// that hold a member ID instead of a user ID, such as queued jobs.
func WithWorkspaceAdminByMemberID(ctx context.Context, memberID, workspaceID int64, apply func(context.Context, WorkspaceMember) error) error {
	return withWorkspaceAdminLock(ctx, workspaceID, func(tx context.Context) (WorkspaceMember, error) {
		return RequireActiveAdminByMemberID(tx, memberID, workspaceID)
	}, apply)
}

func withWorkspaceAdminLock(ctx context.Context, workspaceID int64, lookup func(context.Context) (WorkspaceMember, error), apply func(context.Context, WorkspaceMember) error) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		if _, err := model.Query[Workspace]().LockForUpdate().Find(tx, workspaceID); err != nil {
			return err
		}
		member, err := lookup(tx)
		if err != nil {
			return err
		}
		return apply(tx, member)
	})
}
