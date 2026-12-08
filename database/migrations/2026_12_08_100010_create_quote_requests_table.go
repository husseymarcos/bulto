package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createQuoteRequestsTable(ctx context.Context) error {
	return schema.Create(ctx, "quote_requests", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.ForeignID("rep_member_id")
		table.String("buyer_name")
		table.String("buyer_phone")
		table.Text("buyer_note").Nullable()
		table.Enum("currency", "USD", "ARS")
		table.BigInteger("total_cents")
		table.JSONB("items_json")
		table.Enum("status", "new", "contacted", "closed").Default("new")
		table.Timestamps()

		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").RestrictOnDelete()
		table.Foreign("workspace_id", "rep_member_id").References("workspace_members", "workspace_id", "id").RestrictOnDelete()
		table.Check("quote_requests_total_cents_non_negative", "total_cents >= 0")

		table.Index("workspace_id", "status", "created_at")
		table.Index("workspace_id", "rep_member_id", "created_at")
		table.Index("workspace_id", "catalog_link_id")
	})
}
