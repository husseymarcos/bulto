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

const (
	inviteNone      = 0
	inviteActive    = 1
	inviteDismissed = 2
)

type showStatusRow struct {
	Status   int `db:"status"`
	Eligible int `db:"eligible"`
}

const showStatusSQL = `
select
	case
		when pi.user_id is null then 0
		when pi.dismissed_at is not null then 2
		else 1
	end as status,
	case
		when pi.dismissed_at is not null then 0
		when (select count(*) from workspace_members where workspace_id = ? and role = ? and active = ?) >= ?
			and exists (select 1 from quote_requests where workspace_id = ? and status = ?) then 1
		else 0
	end as eligible
from (select 1) as _one
left join partner_invites pi on pi.user_id = ?`

// Show reports whether to invite a member, and records the first time it does.
// Only admins of a workspace with a team and a closed quote are invited, until
// they dismiss it.
func Show(ctx context.Context, member models.WorkspaceMember) (bool, error) {
	if !member.IsAdmin() {
		return false, nil
	}
	row, err := db.SelectOne[showStatusRow](ctx, showStatusSQL,
		member.WorkspaceID, string(models.RoleRep), true, minReps,
		member.WorkspaceID, string(models.QuoteClosed),
		member.UserID,
	)
	if err != nil {
		return false, err
	}
	if row.Status == inviteDismissed || row.Eligible == 0 {
		return false, nil
	}
	if row.Status == inviteNone {
		if _, err := find(ctx, member.UserID); err != nil {
			return false, err
		}
	}
	return true, nil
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
