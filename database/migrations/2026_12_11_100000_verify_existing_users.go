package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Accounts opened before email verification existed were never sent a link,
// so they keep access instead of being locked out of their workspaces...
func verifyExistingUsers(ctx context.Context) error {
	_, err := db.Exec(ctx, "update users set email_verified_at = created_at where email_verified_at is null")
	return err
}
