package feature_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestRedundantLeftPrefixIndexesDroppedAndSupersetPlansPreserved(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	dropped := []struct {
		table string
		index string
	}{
		{"catalog_events", "catalog_events_workspace_id_occurred_at_index"},
		{"catalog_events", "catalog_events_workspace_id_catalog_link_id_occurred_at_index"},
		{"quote_requests", "quote_requests_workspace_id_catalog_link_id_index"},
		{"catalog_links", "catalog_links_workspace_id_created_by_member_id_index"},
		{"price_lists", "price_lists_workspace_id_index"},
	}

	for _, d := range dropped {
		has, err := schema.HasIndex(ctx, d.table, d.index)
		if err != nil {
			t.Fatalf("schema.HasIndex(%s, %s): %v", d.table, d.index, err)
		}
		if has {
			t.Errorf("redundant index %s on %s still exists", d.index, d.table)
		}
	}

	supersets := []struct {
		table   string
		columns []string
		unique  bool
	}{
		{
			table:   "catalog_events",
			columns: []string{"workspace_id", "occurred_at", "id", "catalog_link_id", "event_type"},
		},
		{
			table:   "catalog_events",
			columns: []string{"workspace_id", "catalog_link_id", "occurred_at", "event_type", "session_hash"},
		},
		{
			table:   "quote_requests",
			columns: []string{"workspace_id", "catalog_link_id", "created_at", "rep_member_id", "currency", "total_cents", "status"},
		},
		{
			table:   "catalog_links",
			columns: []string{"workspace_id", "created_by_member_id", "created_at", "id"},
		},
		{
			table:   "price_lists",
			columns: []string{"workspace_id", "id"},
			unique:  true,
		},
	}

	for _, s := range supersets {
		var (
			has bool
			err error
		)
		if s.unique {
			has, err = schema.HasUnique(ctx, s.table, s.columns...)
		} else {
			has, err = schema.HasIndex(ctx, s.table, s.columns...)
		}
		if err != nil {
			t.Fatalf("schema check on %s(%v): %v", s.table, s.columns, err)
		}
		if !has {
			t.Errorf("superset index on %s(%v) (unique=%v) is missing", s.table, s.columns, s.unique)
		}
	}

	if os.Getenv("DATABASE_URL") != "" && !strings.HasPrefix(os.Getenv("DATABASE_URL"), "sqlite:") {
		return
	}

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))
	link := client.Create(factories.CatalogLink.For("created_by_member", rep).For("price_list", list))

	type planRow struct {
		ID     int    `db:"id"`
		Parent int    `db:"parent"`
		Notuse int    `db:"notused"`
		Detail string `db:"detail"`
	}
	planText := func(query string, args ...any) string {
		rows, err := db.Select[planRow](ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("EXPLAIN QUERY PLAN failed for %q: %v", query, err)
		}
		details := make([]string, len(rows))
		for i, r := range rows {
			details[i] = r.Detail
		}
		return strings.Join(details, "\n")
	}

	start := "2026-05-16 03:00:00"
	end := "2026-06-16 03:00:00"

	cases := []struct {
		name      string
		query     string
		args      []any
		wantIndex string
	}{
		{
			name: "catalog_events workspace+occurred_at",
			query: `SELECT id FROM catalog_events
				WHERE workspace_id = ? AND occurred_at >= ? AND occurred_at < ?
				ORDER BY occurred_at DESC, id DESC LIMIT 20`,
			args:      []any{ws.ID, start, end},
			wantIndex: "catalog_events_workspace_id_occurred_at_id_catalog_link_id_event_type_index",
		},
		{
			name: "catalog_events workspace+link+occurred_at",
			query: `SELECT event_type, session_hash FROM catalog_events
				WHERE workspace_id = ? AND catalog_link_id = ? AND occurred_at >= ? AND occurred_at < ?`,
			args:      []any{ws.ID, link.ID, start, end},
			wantIndex: "catalog_events_workspace_id_catalog_link_id_occurred_at_event_type_session_hash_index",
		},
		{
			name: "quote_requests workspace+link",
			query: `SELECT id FROM quote_requests
				WHERE workspace_id = ? AND catalog_link_id = ?`,
			args:      []any{ws.ID, link.ID},
			wantIndex: "quote_requests_workspace_id_catalog_link_id_created_at_rep_member_id_currency_total_cents_status_index",
		},
		{
			name: "catalog_links workspace+created_by_member",
			query: `SELECT id FROM catalog_links
				WHERE workspace_id = ? AND created_by_member_id = ?
				ORDER BY created_at DESC, id DESC LIMIT 31`,
			args:      []any{ws.ID, rep.ID},
			wantIndex: "catalog_links_workspace_id_created_by_member_id_created_at_id_index",
		},
		{
			name: "price_lists workspace",
			query: `SELECT id FROM price_lists
				WHERE workspace_id = ?`,
			args:      []any{ws.ID},
			wantIndex: "price_lists_workspace_id_id_unique",
		},
	}

	for _, tc := range cases {
		plan := planText(tc.query, tc.args...)
		if strings.Contains(plan, "SCAN ") {
			t.Errorf("%s introduced a full table scan:\n%s", tc.name, plan)
		}
		if !strings.Contains(plan, tc.wantIndex) {
			t.Errorf("%s did not use expected superset index %q:\n%s", tc.name, tc.wantIndex, plan)
		}
	}
}

func BenchmarkCatalogEventsBatchInsert(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))
	link := client.Create(factories.CatalogLink.For("created_by_member", rep).For("price_list", list))
	product := client.Create(factories.Product.Recycle(ws))

	baseTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	insertBatch := func(offset, count int) error {
		return db.Transaction(ctx, func(tx context.Context) error {
			for i := range count {
				idx := offset + i
				at := baseTime.Add(time.Duration(idx) * time.Second).Format("2006-01-02 15:04:05")
				if _, err := db.Exec(tx,
					`INSERT INTO catalog_events (workspace_id, catalog_link_id, product_id, event_type, session_hash, metadata_json, occurred_at)
					 VALUES (?, ?, ?, ?, ?, '{}', ?)`,
					ws.ID, link.ID, product.ID, string(models.EventProductView), fmt.Sprintf("sess-%06d", idx), at,
				); err != nil {
					return err
				}
			}
			return nil
		})
	}

	// Pre-seed 5,000 rows so secondary B-trees have multi-level depth.
	if err := insertBatch(0, 5000); err != nil {
		b.Fatal(err)
	}

	type maxRow struct {
		MaxID int64 `db:"max_id"`
	}
	rows, err := db.Select[maxRow](ctx, `SELECT COALESCE(MAX(id), 0) AS max_id FROM catalog_events`)
	if err != nil {
		b.Fatal(err)
	}
	baseMaxID := rows[0].MaxID

	const batchSize = 200
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if err := insertBatch(5000+i*batchSize, batchSize); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if _, err := db.Exec(ctx, `DELETE FROM catalog_events WHERE id > ?`, baseMaxID); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

func BenchmarkQuoteRequestsBatchInsert(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))
	link := client.Create(factories.CatalogLink.For("created_by_member", rep).For("price_list", list))

	baseTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	insertBatch := func(offset, count int) error {
		return db.Transaction(ctx, func(tx context.Context) error {
			for i := range count {
				idx := offset + i
				at := baseTime.Add(time.Duration(idx) * time.Second).Format("2006-01-02 15:04:05")
				if _, err := db.Exec(tx,
					`INSERT INTO quote_requests (workspace_id, catalog_link_id, rep_member_id, buyer_name, buyer_phone, currency, total_cents, items_json, status, created_at, updated_at)
					 VALUES (?, ?, ?, ?, ?, 'ARS', ?, '[]', 'new', ?, ?)`,
					ws.ID, link.ID, rep.ID, fmt.Sprintf("Buyer %d", idx), "+5491112345678", int64(10000+idx), at, at,
				); err != nil {
					return err
				}
			}
			return nil
		})
	}

	// Pre-seed 5,000 rows so secondary B-trees have multi-level depth.
	if err := insertBatch(0, 5000); err != nil {
		b.Fatal(err)
	}

	type maxRow struct {
		MaxID int64 `db:"max_id"`
	}
	rows, err := db.Select[maxRow](ctx, `SELECT COALESCE(MAX(id), 0) AS max_id FROM quote_requests`)
	if err != nil {
		b.Fatal(err)
	}
	baseMaxID := rows[0].MaxID

	const batchSize = 200
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if err := insertBatch(5000+i*batchSize, batchSize); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if _, err := db.Exec(ctx, `DELETE FROM quote_requests WHERE id > ?`, baseMaxID); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
