package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Each of these five non-unique, non-partial indexes is a strict left prefix
// of an existing wider (or unique) index on the same table, so queries that
// previously used them are served by the superset index without extra write
// amplification on every insert, update, or delete:
//
//   - catalog_events_workspace_id_occurred_at_index
//     covered by (workspace_id, occurred_at, id, catalog_link_id, event_type)
//   - catalog_events_workspace_id_catalog_link_id_occurred_at_index
//     covered by (workspace_id, catalog_link_id, occurred_at, event_type, session_hash)
//   - quote_requests_workspace_id_catalog_link_id_index
//     covered by (workspace_id, catalog_link_id, created_at, rep_member_id, currency, total_cents, status)
//   - catalog_links_workspace_id_created_by_member_id_index
//     covered by (workspace_id, created_by_member_id, created_at, id)
//   - price_lists_workspace_id_index
//     covered by UNIQUE(workspace_id, id)
func dropRedundantLeftPrefixIndexes(ctx context.Context) error {
	indexes := []string{
		"catalog_events_workspace_id_occurred_at_index",
		"catalog_events_workspace_id_catalog_link_id_occurred_at_index",
		"quote_requests_workspace_id_catalog_link_id_index",
		"catalog_links_workspace_id_created_by_member_id_index",
		"price_lists_workspace_id_index",
	}

	for _, name := range indexes {
		if _, err := db.Exec(ctx, "DROP INDEX IF EXISTS "+name); err != nil {
			return err
		}
	}

	return nil
}
