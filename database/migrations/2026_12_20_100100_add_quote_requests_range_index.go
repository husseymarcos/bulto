package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Analytics and dashboard quote queries filter quote_requests by workspace,
// catalog_link_id IN (...), and created_at range without pinning status or
// rep_member_id for admins. Without created_at behind catalog_link_id, SQLite
// scans every historical quote on those links and fetches full rows (including
// items_json). Covering the dashboard projection columns keeps dashboard quote
// reads index-only and lets analytics quote tallies seek the date range.
func addQuoteRequestsRangeIndex(ctx context.Context) error {
	return schema.Alter(ctx, "quote_requests", func(table *schema.Blueprint) {
		table.Index("workspace_id", "catalog_link_id", "created_at", "rep_member_id", "currency", "total_cents", "status")
	})
}
