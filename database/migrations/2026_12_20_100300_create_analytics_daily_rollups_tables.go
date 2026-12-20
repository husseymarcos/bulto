package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Materialized daily rollup tables for intent/metrics.go (Analytics and
// Dashboard). Calendar days are bucketed in America/Argentina/Buenos_Aires
// (UTC-3 year-round since 2009), matching intent.Location().
//
// Triggers keep the rollups atomically synchronized with every write,
// status update, and delete (including ON DELETE CASCADE) on
// catalog_events and quote_requests, while foreign keys also cascade
// workspace, catalog_link, and product deletes directly.
func createAnalyticsDailyRollupsTables(ctx context.Context) error {
	if err := schema.Create(ctx, "daily_event_counts", func(table *schema.Blueprint) {
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.String("local_day").Length(10)
		table.String("event_type").Length(32)
		table.BigInteger("event_count").Default(0)

		table.Primary("workspace_id", "catalog_link_id", "local_day", "event_type")
		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Index("workspace_id", "local_day", "catalog_link_id", "event_type", "event_count")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "daily_product_views", func(table *schema.Blueprint) {
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.String("local_day").Length(10)
		table.ForeignID("product_id")
		table.BigInteger("view_count").Default(0)

		table.Primary("workspace_id", "catalog_link_id", "local_day", "product_id")
		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "product_id").References("products", "workspace_id", "id").CascadeOnDelete()
		table.Index("workspace_id", "local_day", "product_id", "catalog_link_id", "view_count")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "daily_sessions", func(table *schema.Blueprint) {
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.String("local_day").Length(10)
		table.String("session_hash").Length(64)
		table.BigInteger("event_count").Default(0)

		table.Primary("workspace_id", "catalog_link_id", "local_day", "session_hash")
		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Index("workspace_id", "local_day", "catalog_link_id", "session_hash")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "daily_quote_rollups", func(table *schema.Blueprint) {
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.ForeignID("rep_member_id")
		table.String("local_day").Length(10)
		table.Enum("currency", "USD", "ARS")
		table.Enum("status", "new", "contacted", "closed")
		table.BigInteger("quote_count").Default(0)
		table.BigInteger("priced_quote_count").Default(0)
		table.BigInteger("total_cents").Default(0)

		table.Primary("workspace_id", "catalog_link_id", "rep_member_id", "local_day", "currency", "status")
		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "rep_member_id").References("workspace_members", "workspace_id", "id").CascadeOnDelete()
		table.Index("workspace_id", "local_day", "catalog_link_id", "rep_member_id")
		table.Index("workspace_id", "rep_member_id", "catalog_link_id", "local_day")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "daily_product_quotes", func(table *schema.Blueprint) {
		table.ForeignID("workspace_id").Constrained().CascadeOnDelete()
		table.ForeignID("catalog_link_id")
		table.ForeignID("rep_member_id")
		table.String("local_day").Length(10)
		table.BigInteger("product_id")
		table.BigInteger("quote_count").Default(0)

		table.Primary("workspace_id", "catalog_link_id", "rep_member_id", "local_day", "product_id")
		table.Foreign("workspace_id", "catalog_link_id").References("catalog_links", "workspace_id", "id").CascadeOnDelete()
		table.Foreign("workspace_id", "rep_member_id").References("workspace_members", "workspace_id", "id").CascadeOnDelete()
		table.Index("workspace_id", "local_day", "product_id", "catalog_link_id", "rep_member_id")
	}); err != nil {
		return err
	}

	statements := []string{
		// Backfill existing rows before enabling incremental triggers.
		`INSERT INTO daily_event_counts (workspace_id, catalog_link_id, local_day, event_type, event_count)
		 SELECT workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), event_type, COUNT(*)
		 FROM catalog_events
		 WHERE event_type IN ('link_open', 'product_view', 'add_to_cart', 'search')
		 GROUP BY workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), event_type`,

		`INSERT INTO daily_product_views (workspace_id, catalog_link_id, local_day, product_id, view_count)
		 SELECT workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), product_id, COUNT(*)
		 FROM catalog_events
		 WHERE event_type = 'product_view' AND product_id IS NOT NULL
		 GROUP BY workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), product_id`,

		`INSERT INTO daily_sessions (workspace_id, catalog_link_id, local_day, session_hash, event_count)
		 SELECT workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), session_hash, COUNT(*)
		 FROM catalog_events
		 GROUP BY workspace_id, catalog_link_id, date(occurred_at, '-3 hours'), session_hash`,

		`INSERT INTO daily_quote_rollups (workspace_id, catalog_link_id, rep_member_id, local_day, currency, status, quote_count, priced_quote_count, total_cents)
		 SELECT workspace_id, catalog_link_id, rep_member_id, date(created_at, '-3 hours'), currency, status,
		        COUNT(*),
		        SUM(CASE WHEN total_cents > 0 THEN 1 ELSE 0 END),
		        SUM(CASE WHEN total_cents > 0 THEN total_cents ELSE 0 END)
		 FROM quote_requests
		 GROUP BY workspace_id, catalog_link_id, rep_member_id, date(created_at, '-3 hours'), currency, status`,

		`INSERT INTO daily_product_quotes (workspace_id, catalog_link_id, rep_member_id, local_day, product_id, quote_count)
		 SELECT workspace_id, catalog_link_id, rep_member_id, local_day, product_id, COUNT(*)
		 FROM (
		     SELECT DISTINCT
		         qr.id,
		         qr.workspace_id,
		         qr.catalog_link_id,
		         qr.rep_member_id,
		         date(qr.created_at, '-3 hours') AS local_day,
		         CAST(json_extract(je.value, '$.product_id') AS INTEGER) AS product_id
		     FROM quote_requests qr,
		          json_each(CASE WHEN json_valid(qr.items_json) AND json_type(qr.items_json) = 'array' THEN qr.items_json ELSE '[]' END) je
		     WHERE json_extract(je.value, '$.product_id') IS NOT NULL
		 )
		 GROUP BY workspace_id, catalog_link_id, rep_member_id, local_day, product_id`,

		// Incremental triggers for catalog_events.
		`CREATE TRIGGER catalog_events_ai_event_counts
		 AFTER INSERT ON catalog_events
		 WHEN NEW.event_type IN ('link_open', 'product_view', 'add_to_cart', 'search')
		 BEGIN
		     INSERT INTO daily_event_counts (workspace_id, catalog_link_id, local_day, event_type, event_count)
		     VALUES (NEW.workspace_id, NEW.catalog_link_id, date(NEW.occurred_at, '-3 hours'), NEW.event_type, 1)
		     ON CONFLICT (workspace_id, catalog_link_id, local_day, event_type)
		     DO UPDATE SET event_count = event_count + 1;
		 END`,

		`CREATE TRIGGER catalog_events_ad_event_counts
		 AFTER DELETE ON catalog_events
		 WHEN OLD.event_type IN ('link_open', 'product_view', 'add_to_cart', 'search')
		 BEGIN
		     UPDATE daily_event_counts
		     SET event_count = event_count - 1
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND event_type = OLD.event_type;
		     DELETE FROM daily_event_counts
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND event_type = OLD.event_type
		       AND event_count <= 0;
		 END`,

		`CREATE TRIGGER catalog_events_ai_product_views
		 AFTER INSERT ON catalog_events
		 WHEN NEW.event_type = 'product_view' AND NEW.product_id IS NOT NULL
		 BEGIN
		     INSERT INTO daily_product_views (workspace_id, catalog_link_id, local_day, product_id, view_count)
		     VALUES (NEW.workspace_id, NEW.catalog_link_id, date(NEW.occurred_at, '-3 hours'), NEW.product_id, 1)
		     ON CONFLICT (workspace_id, catalog_link_id, local_day, product_id)
		     DO UPDATE SET view_count = view_count + 1;
		 END`,

		`CREATE TRIGGER catalog_events_ad_product_views
		 AFTER DELETE ON catalog_events
		 WHEN OLD.event_type = 'product_view' AND OLD.product_id IS NOT NULL
		 BEGIN
		     UPDATE daily_product_views
		     SET view_count = view_count - 1
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND product_id = OLD.product_id;
		     DELETE FROM daily_product_views
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND product_id = OLD.product_id
		       AND view_count <= 0;
		 END`,

		`CREATE TRIGGER catalog_events_ai_sessions
		 AFTER INSERT ON catalog_events
		 BEGIN
		     INSERT INTO daily_sessions (workspace_id, catalog_link_id, local_day, session_hash, event_count)
		     VALUES (NEW.workspace_id, NEW.catalog_link_id, date(NEW.occurred_at, '-3 hours'), NEW.session_hash, 1)
		     ON CONFLICT (workspace_id, catalog_link_id, local_day, session_hash)
		     DO UPDATE SET event_count = event_count + 1;
		 END`,

		`CREATE TRIGGER catalog_events_ad_sessions
		 AFTER DELETE ON catalog_events
		 BEGIN
		     UPDATE daily_sessions
		     SET event_count = event_count - 1
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND session_hash = OLD.session_hash;
		     DELETE FROM daily_sessions
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND local_day = date(OLD.occurred_at, '-3 hours')
		       AND session_hash = OLD.session_hash
		       AND event_count <= 0;
		 END`,

		// Incremental triggers for quote_requests.
		`CREATE TRIGGER quote_requests_ai_daily_rollups
		 AFTER INSERT ON quote_requests
		 BEGIN
		     INSERT INTO daily_quote_rollups (workspace_id, catalog_link_id, rep_member_id, local_day, currency, status, quote_count, priced_quote_count, total_cents)
		     VALUES (
		         NEW.workspace_id, NEW.catalog_link_id, NEW.rep_member_id, date(NEW.created_at, '-3 hours'),
		         NEW.currency, NEW.status, 1,
		         CASE WHEN NEW.total_cents > 0 THEN 1 ELSE 0 END,
		         CASE WHEN NEW.total_cents > 0 THEN NEW.total_cents ELSE 0 END
		     )
		     ON CONFLICT (workspace_id, catalog_link_id, rep_member_id, local_day, currency, status)
		     DO UPDATE SET
		         quote_count = quote_count + 1,
		         priced_quote_count = priced_quote_count + excluded.priced_quote_count,
		         total_cents = total_cents + excluded.total_cents;

		     INSERT INTO daily_product_quotes (workspace_id, catalog_link_id, rep_member_id, local_day, product_id, quote_count)
		     SELECT NEW.workspace_id, NEW.catalog_link_id, NEW.rep_member_id, date(NEW.created_at, '-3 hours'), pid, 1
		     FROM (
		         SELECT DISTINCT CAST(json_extract(value, '$.product_id') AS INTEGER) AS pid
		         FROM json_each(CASE WHEN json_valid(NEW.items_json) AND json_type(NEW.items_json) = 'array' THEN NEW.items_json ELSE '[]' END)
		         WHERE json_extract(value, '$.product_id') IS NOT NULL
		     )
		     WHERE pid IS NOT NULL
		     ON CONFLICT (workspace_id, catalog_link_id, rep_member_id, local_day, product_id)
		     DO UPDATE SET quote_count = quote_count + 1;
		 END`,

		`CREATE TRIGGER quote_requests_au_daily_rollups
		 AFTER UPDATE OF catalog_link_id, rep_member_id, currency, total_cents, status, created_at ON quote_requests
		 BEGIN
		     UPDATE daily_quote_rollups
		     SET quote_count = quote_count - 1,
		         priced_quote_count = priced_quote_count - CASE WHEN OLD.total_cents > 0 THEN 1 ELSE 0 END,
		         total_cents = total_cents - CASE WHEN OLD.total_cents > 0 THEN OLD.total_cents ELSE 0 END
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND currency = OLD.currency
		       AND status = OLD.status;
		     DELETE FROM daily_quote_rollups
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND currency = OLD.currency
		       AND status = OLD.status
		       AND quote_count <= 0;

		     INSERT INTO daily_quote_rollups (workspace_id, catalog_link_id, rep_member_id, local_day, currency, status, quote_count, priced_quote_count, total_cents)
		     VALUES (
		         NEW.workspace_id, NEW.catalog_link_id, NEW.rep_member_id, date(NEW.created_at, '-3 hours'),
		         NEW.currency, NEW.status, 1,
		         CASE WHEN NEW.total_cents > 0 THEN 1 ELSE 0 END,
		         CASE WHEN NEW.total_cents > 0 THEN NEW.total_cents ELSE 0 END
		     )
		     ON CONFLICT (workspace_id, catalog_link_id, rep_member_id, local_day, currency, status)
		     DO UPDATE SET
		         quote_count = quote_count + 1,
		         priced_quote_count = priced_quote_count + excluded.priced_quote_count,
		         total_cents = total_cents + excluded.total_cents;
		 END`,

		`CREATE TRIGGER quote_requests_au_daily_product_quotes
		 AFTER UPDATE OF catalog_link_id, rep_member_id, created_at, items_json ON quote_requests
		 WHEN OLD.items_json IS NOT NEW.items_json
		   OR OLD.catalog_link_id != NEW.catalog_link_id
		   OR OLD.rep_member_id != NEW.rep_member_id
		   OR OLD.created_at IS NOT NEW.created_at
		 BEGIN
		     UPDATE daily_product_quotes
		     SET quote_count = quote_count - 1
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND product_id IN (
		           SELECT DISTINCT CAST(json_extract(value, '$.product_id') AS INTEGER)
		           FROM json_each(CASE WHEN json_valid(OLD.items_json) AND json_type(OLD.items_json) = 'array' THEN OLD.items_json ELSE '[]' END)
		           WHERE json_extract(value, '$.product_id') IS NOT NULL
		       );
		     DELETE FROM daily_product_quotes
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND quote_count <= 0;

		     INSERT INTO daily_product_quotes (workspace_id, catalog_link_id, rep_member_id, local_day, product_id, quote_count)
		     SELECT NEW.workspace_id, NEW.catalog_link_id, NEW.rep_member_id, date(NEW.created_at, '-3 hours'), pid, 1
		     FROM (
		         SELECT DISTINCT CAST(json_extract(value, '$.product_id') AS INTEGER) AS pid
		         FROM json_each(CASE WHEN json_valid(NEW.items_json) AND json_type(NEW.items_json) = 'array' THEN NEW.items_json ELSE '[]' END)
		         WHERE json_extract(value, '$.product_id') IS NOT NULL
		     )
		     WHERE pid IS NOT NULL
		     ON CONFLICT (workspace_id, catalog_link_id, rep_member_id, local_day, product_id)
		     DO UPDATE SET quote_count = quote_count + 1;
		 END`,

		`CREATE TRIGGER quote_requests_ad_daily_rollups
		 AFTER DELETE ON quote_requests
		 BEGIN
		     UPDATE daily_quote_rollups
		     SET quote_count = quote_count - 1,
		         priced_quote_count = priced_quote_count - CASE WHEN OLD.total_cents > 0 THEN 1 ELSE 0 END,
		         total_cents = total_cents - CASE WHEN OLD.total_cents > 0 THEN OLD.total_cents ELSE 0 END
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND currency = OLD.currency
		       AND status = OLD.status;
		     DELETE FROM daily_quote_rollups
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND currency = OLD.currency
		       AND status = OLD.status
		       AND quote_count <= 0;

		     UPDATE daily_product_quotes
		     SET quote_count = quote_count - 1
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND product_id IN (
		           SELECT DISTINCT CAST(json_extract(value, '$.product_id') AS INTEGER)
		           FROM json_each(CASE WHEN json_valid(OLD.items_json) AND json_type(OLD.items_json) = 'array' THEN OLD.items_json ELSE '[]' END)
		           WHERE json_extract(value, '$.product_id') IS NOT NULL
		       );
		     DELETE FROM daily_product_quotes
		     WHERE workspace_id = OLD.workspace_id
		       AND catalog_link_id = OLD.catalog_link_id
		       AND rep_member_id = OLD.rep_member_id
		       AND local_day = date(OLD.created_at, '-3 hours')
		       AND quote_count <= 0;
		 END`,
	}

	for _, stmt := range statements {
		if _, err := db.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
