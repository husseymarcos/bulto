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

// Show reports whether to invite a member, and records the first time it does.
// Only admins of a workspace with a team and a closed quote are invited, until
// they dismiss it.
func Show(ctx context.Context, member models.WorkspaceMember) (bool, error) {
	if !member.IsAdmin() {
		return false, nil
	}
	dismissed, err := model.Query[models.PartnerInvite]().
		WhereEq("user_id", member.UserID).WhereNotNull("dismissed_at").Exists(ctx)
	if err != nil || dismissed {
		return false, err
	}
	reps, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", member.WorkspaceID).
		WhereEq("role", models.RoleRep).
		WhereEq("active", true).
		Count(ctx)
	if err != nil || reps < minReps {
		return false, err
	}
	sold, err := model.Query[models.QuoteRequest]().
		WhereEq("workspace_id", member.WorkspaceID).
		WhereEq("status", models.QuoteClosed).
		Exists(ctx)
	if err != nil || !sold {
		return false, err
	}
	_, err = find(ctx, member.UserID)
	return err == nil, err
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
