package feature_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/migrations"
	"app/intent"
	"app/internal/sqlite"
	"app/models"
)

func newBenchSetup(b *testing.B, cfgMut func(*db.Config)) (context.Context, *db.DB, models.CatalogLink) {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "bench.sqlite")
	cfg := db.Config{
		URL:            "sqlite:" + dbPath + "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-64000)",
		MaxConnections: 10,
	}
	if cfgMut != nil {
		cfgMut(&cfg)
	}
	conn, err := db.Open(cfg, sqlite.Driver)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = conn.Close() })

	ctx := conn.Context(context.Background())
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
		b.Fatal(err)
	}

	ws := models.Workspace{Name: "Bench Co", Slug: "bench-co", DefaultCurrency: models.ARS}
	if err := model.Create(ctx, &ws); err != nil {
		b.Fatal(err)
	}
	user := models.User{Name: "Bench Admin", Email: "bench@example.com", Password: "x"}
	if err := model.Create(ctx, &user); err != nil {
		b.Fatal(err)
	}
	member := models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, Role: models.RoleAdmin, Active: true}
	if err := model.Create(ctx, &member); err != nil {
		b.Fatal(err)
	}
	list := models.PriceList{WorkspaceID: ws.ID, Name: "Mayorista", Currency: models.ARS, ShowPrices: true}
	if err := model.Create(ctx, &list); err != nil {
		b.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID:       ws.ID,
		CreatedByMemberID: member.ID,
		PriceListID:       list.ID,
		Token:             "bench-link",
		Title:             "Bench Link",
		Scope:             models.ScopeFull,
		Active:            true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}
	return ctx, conn, link
}

// BenchmarkRecordDuplicateBeaconConcurrent measures concurrent duplicate beacon
// dedup throughput (e.g., reloads / repeated product views by the same session).
func BenchmarkRecordDuplicateBeaconConcurrent(b *testing.B) {
	ctx, _, link := newBenchSetup(b, nil)
	buyer := intent.Buyer{SessionHash: "bench-session-dup"}
	event := intent.Event{Type: models.EventLinkOpen}
	if err := intent.Record(ctx, link, buyer, event); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := intent.Record(ctx, link, buyer, event); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

// BenchmarkRecordMixedBeaconsConcurrent measures concurrent beacon throughput
// with 90% duplicates and 10% fresh unique events competing for the write lock.
func BenchmarkRecordMixedBeaconsConcurrent(b *testing.B) {
	ctx, _, link := newBenchSetup(b, nil)
	dupBuyer := intent.Buyer{SessionHash: "bench-session-dup"}
	event := intent.Event{Type: models.EventLinkOpen}
	if err := intent.Record(ctx, link, dupBuyer, event); err != nil {
		b.Fatal(err)
	}

	var seq atomic.Int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := seq.Add(1)
			buyer := dupBuyer
			if n%10 == 0 {
				buyer = intent.Buyer{SessionHash: fmt.Sprintf("bench-session-%d", n)}
			}
			if err := intent.Record(ctx, link, buyer, event); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

// BenchmarkSQLiteLargeReadScan compares full-table read scans with and without
// SQLite mmap_size(268435456) on a ~15MB file-backed database.
func BenchmarkSQLiteLargeReadScan(b *testing.B) {
	dbPath := filepath.Join(b.TempDir(), "mmap_bench.sqlite")
	setupConn, err := db.Open(db.Config{
		URL: "sqlite:" + dbPath + "?_pragma=synchronous(OFF)&_pragma=temp_store(MEMORY)",
	}, sqlite.Driver)
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	if _, err := setupConn.Exec(ctx, `
		CREATE TABLE bench_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workspace_id INTEGER NOT NULL,
			payload TEXT NOT NULL
		)
	`); err != nil {
		b.Fatal(err)
	}
	// Insert 30,000 rows with 512-byte payloads (~16 MB database).
	payload := strings.Repeat("x", 512)
	tx, err := setupConn.Begin(ctx)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 30_000 {
		if _, err := tx.Exec(ctx, `INSERT INTO bench_items (workspace_id, payload) VALUES (?, ?)`, (i%5)+1, payload); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		b.Fatal(err)
	}
	if _, err := setupConn.Exec(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		b.Fatal(err)
	}
	if err := setupConn.Close(); err != nil {
		b.Fatal(err)
	}

	cases := []struct {
		name   string
		pragma string
	}{
		{"without_mmap", "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-2000)"},
		{"with_mmap_256MB", "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-2000)&_pragma=mmap_size(268435456)"},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			conn, err := db.Open(db.Config{
				URL:            "sqlite:" + dbPath + tc.pragma,
				MaxConnections: 4,
			}, sqlite.Driver)
			if err != nil {
				b.Fatal(err)
			}
			defer conn.Close()

			b.ResetTimer()
			for b.Loop() {
				count, err := conn.SelectOne[int64](ctx, `SELECT count(*) FROM bench_items WHERE workspace_id = ? AND length(payload) > 100`, 3)
				if err != nil || count != 6000 {
					b.Fatalf("count=%d err=%v", count, err)
				}
			}
		})
	}
}

// BenchmarkSQLiteReadWriteSeparation evaluates separating SQLite reads onto
// DB_READ_HOSTS with query_only(1) vs a single shared connection pool when
// concurrent write transactions saturate the writer pool.
func BenchmarkSQLiteReadWriteSeparation(b *testing.B) {
	for _, separate := range []bool{false, true} {
		name := "single_pool"
		if separate {
			name = "separate_read_pool_query_only"
		}
		b.Run(name, func(b *testing.B) {
			dbPath := filepath.Join(b.TempDir(), "rw_bench.sqlite")
			baseParams := "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-64000)&_pragma=mmap_size(268435456)"
			cfg := db.Config{
				URL:            "sqlite:" + dbPath + baseParams,
				MaxConnections: 4,
			}
			if separate {
				cfg.ReadHosts = []string{"sqlite://" + dbPath + baseParams + "&_pragma=query_only(1)"}
				cfg.Sticky = config.NeverSticky
			}
			conn, err := db.Open(cfg, sqlite.Driver)
			if err != nil {
				b.Fatal(err)
			}
			defer conn.Close()

			ctx := conn.Context(context.Background())
			if _, err := conn.Exec(ctx, `CREATE TABLE kv (id INTEGER PRIMARY KEY AUTOINCREMENT, v TEXT NOT NULL)`); err != nil {
				b.Fatal(err)
			}
			for i := range 100 {
				if _, err := conn.Exec(ctx, `INSERT INTO kv (v) VALUES (?)`, fmt.Sprintf("val-%d", i)); err != nil {
					b.Fatal(err)
				}
			}

			// Start background writers holding short write transactions to create
			// writer-pool contention.
			stop := make(chan struct{})
			done := make(chan struct{}, 4)
			for range 4 {
				go func() {
					defer func() { done <- struct{}{} }()
					for {
						select {
						case <-stop:
							return
						default:
							_ = db.Transaction(ctx, func(txCtx context.Context) error {
								_, err := db.Exec(txCtx, `UPDATE kv SET v = ? WHERE id = 1`, time.Now().Format(time.RFC3339Nano))
								time.Sleep(1 * time.Millisecond)
								return err
							})
						}
					}
				}()
			}

			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					var cnt int64
					if err := conn.SelectOneInto(ctx, &cnt, `SELECT count(*) FROM kv`); err != nil || cnt < 100 {
						b.Errorf("read err=%v cnt=%d", err, cnt)
						return
					}
				}
			})
			b.StopTimer()
			close(stop)
			for range 4 {
				<-done
			}
		})
	}
}

func TestSQLiteReadHostsQueryOnlySupported(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ro_test.sqlite")
	baseParams := "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-64000)&_pragma=mmap_size(268435456)"
	conn, err := db.Open(db.Config{
		URL:            "sqlite:" + dbPath + baseParams,
		ReadHosts:      []string{"sqlite://" + dbPath + baseParams + "&_pragma=query_only(1)"},
		Sticky:         config.NeverSticky,
		MaxConnections: 4,
	}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	ctx := conn.Context(context.Background())
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
		t.Fatalf("migrations with read host failed: %v", err)
	}

	ws := models.Workspace{Name: "RO Co", Slug: "ro-co", DefaultCurrency: models.ARS}
	if err := model.Create(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	got, err := model.Query[models.Workspace]().Find(ctx, ws.ID)
	if err != nil {
		t.Fatalf("read from query_only replica failed: %v", err)
	}
	if got.Slug != "ro-co" {
		t.Fatalf("got slug %q, want %q", got.Slug, "ro-co")
	}
}

func TestRecorderConcurrentDedupRaceSafety(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "race_test.sqlite")
	baseParams := "?_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-64000)&_pragma=mmap_size(268435456)"
	conn, err := db.Open(db.Config{
		URL:            "sqlite:" + dbPath + baseParams,
		ReadHosts:      []string{"sqlite://" + dbPath + baseParams + "&_pragma=query_only(1)"},
		Sticky:         config.NeverSticky,
		MaxConnections: 10,
	}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	ctx := conn.Context(context.Background())
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	ws := models.Workspace{Name: "Race Co", Slug: "race-co", DefaultCurrency: models.ARS}
	if err := model.Create(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	user := models.User{Name: "Admin", Email: "race@example.com", Password: "x"}
	if err := model.Create(ctx, &user); err != nil {
		t.Fatal(err)
	}
	member := models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, Role: models.RoleAdmin, Active: true}
	if err := model.Create(ctx, &member); err != nil {
		t.Fatal(err)
	}
	list := models.PriceList{WorkspaceID: ws.ID, Name: "Mayorista", Currency: models.ARS, ShowPrices: true}
	if err := model.Create(ctx, &list); err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "race-link", Title: "Race Link", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	// Missing link must still fail with NotFoundError.
	missingLink := link
	missingLink.ID = 999999
	err = intent.Record(ctx, missingLink, intent.Buyer{SessionHash: "s-missing"}, intent.Event{Type: models.EventLinkOpen})
	var notFound *db.NotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("missing link err = %v, want *db.NotFoundError", err)
	}

	// 16 goroutines racing to record the exact same fresh event must produce 1 row.
	buyer := intent.Buyer{SessionHash: "race-session"}
	event := intent.Event{Type: models.EventLinkOpen}
	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := intent.Record(ctx, link, buyer, event); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent intent.Record failed: %v", err)
	}

	count, err := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", ws.ID).
		WhereEq("catalog_link_id", link.ID).
		WhereEq("session_hash", buyer.SessionHash).
		WhereEq("event_type", models.EventLinkOpen).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("catalog_events count = %d, want 1", count)
	}
}
