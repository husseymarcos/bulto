package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPartnerInvitesTable(ctx context.Context) error {
	return schema.Create(ctx, "partner_invites", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Unique().Constrained().CascadeOnDelete()
		table.Timestamp("opened_at").Nullable()
		table.Timestamp("dismissed_at").Nullable()
		table.Timestamps()
	})
}
