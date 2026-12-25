// Package partnerinvite invites admins who run a sales team to Liquida, the
// sister app that works out sales commissions.
package partnerinvite

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// URL is Liquida's landing. from and at tell it which sign-ups came from here.
const URL = "https://liquida.click/?from=bulto&at=inicio"

// minReps is how many reps make commissions worth automating.
const minReps = 2

const inviteStatusSQL = `
select case when dismissed_at is not null then 1 else 0 end
from partner_invites
where user_id = ?
limit 1`

const eligibleSQL = `
select case when
	(select count(*) from workspace_members where workspace_id = ? and role = ? and active = ?) >= ?
	and exists (select 1 from quote_requests where workspace_id = ? and status = ?)
then 1 else 0 end`

// Show reports whether to invite a member, and records the first time it does.
// Only admins of a workspace with a team and a closed quote are invited, until
// they dismiss it.
func Show(ctx context.Context, member models.WorkspaceMember) (bool, error) {
	if !member.IsAdmin() {
		return false, nil
	}
	dismissed, err := db.SelectOne[int](ctx, inviteStatusSQL, member.UserID)
	var hasInvite bool
	switch {
	case err == nil:
		if dismissed == 1 {
			return false, nil
		}
		hasInvite = true
	case db.IsNotFound(err):
		hasInvite = false
	default:
		return false, err
	}

	eligible, err := isEligible(ctx, member.WorkspaceID)
	if err != nil || !eligible {
		return false, err
	}
	if !hasInvite {
		if _, err := find(ctx, member.UserID); err != nil {
			return false, err
		}
	}
	return true, nil
}

func isEligible(ctx context.Context, workspaceID int64) (bool, error) {
	ok, err := db.SelectOne[int](ctx, eligibleSQL,
		workspaceID, string(models.RoleRep), true, minReps,
		workspaceID, string(models.QuoteClosed),
	)
	return ok == 1, err
}

// Open records that the person followed the invitation.
func Open(ctx context.Context, userID int64) error {
	return stamp(ctx, userID, "opened_at")
}

// Dismiss stops inviting the person, in every workspace.
func Dismiss(ctx context.Context, userID int64) error {
	return stamp(ctx, userID, "dismissed_at")
}

func stamp(ctx context.Context, userID int64, column string) error {
	invite, err := find(ctx, userID)
	if err != nil {
		return err
	}
	return model.Update(ctx, &invite, db.Values{column: time.Now()})
}

func find(ctx context.Context, userID int64) (models.PartnerInvite, error) {
	invite, _, err := model.FirstOrCreate[models.PartnerInvite](ctx, db.Values{"user_id": userID}, nil)
	return invite, err
}
