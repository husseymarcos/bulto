package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
	"go.laravel.com/db"

	"app/internal/sqlite"
)

func TestDriverSchemesAndCode(t *testing.T) {
	schemes := sqlite.Driver.Schemes()
	if len(schemes) != 1 || schemes[0] != "sqlite" {
		t.Fatalf("Schemes() = %v, want [sqlite]", schemes)
	}
	if got := sqlite.Driver.Code(sqlite3.Error{Code: sqlite3.ErrConstraint}); got != "" {
		t.Fatalf("Code() = %q, want empty string", got)
	}
}

func TestDriverFilePragmasAndRelativePath(t *testing.T) {
	dir := t.TempDir()
	conn, err := db.Open(db.Config{
		URL:      "sqlite:sub.sqlite?_pragma=synchronous(OFF)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-32000)",
		BasePath: dir,
		Init:     []string{"PRAGMA application_id = 4242"},
	}, sqlite.Driver)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	ctx := context.Background()

	var fk int
	if err := conn.SelectOneInto(ctx, &fk, "PRAGMA foreign_keys"); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, err = %v; want 1", fk, err)
	}
	var busy int
	if err := conn.SelectOneInto(ctx, &busy, "PRAGMA busy_timeout"); err != nil || busy != 5000 {
		t.Fatalf("busy_timeout = %d, err = %v; want 5000", busy, err)
	}
	var journal string
	if err := conn.SelectOneInto(ctx, &journal, "PRAGMA journal_mode"); err != nil || strings.ToLower(journal) != "wal" {
		t.Fatalf("journal_mode = %q, err = %v; want wal", journal, err)
	}
	var syncMode int
	if err := conn.SelectOneInto(ctx, &syncMode, "PRAGMA synchronous"); err != nil || syncMode != 0 {
		t.Fatalf("synchronous = %d, err = %v; want 0 (OFF)", syncMode, err)
	}
	var tempStore int
	if err := conn.SelectOneInto(ctx, &tempStore, "PRAGMA temp_store"); err != nil || tempStore != 2 {
		t.Fatalf("temp_store = %d, err = %v; want 2 (MEMORY)", tempStore, err)
	}
	var cacheSize int
	if err := conn.SelectOneInto(ctx, &cacheSize, "PRAGMA cache_size"); err != nil || cacheSize != -32000 {
		t.Fatalf("cache_size = %d, err = %v; want -32000", cacheSize, err)
	}
	var appID int
	if err := conn.SelectOneInto(ctx, &appID, "PRAGMA application_id"); err != nil || appID != 4242 {
		t.Fatalf("application_id = %d, err = %v; want 4242", appID, err)
	}
}

func TestDriverMemoryPoolAndTimestamps(t *testing.T) {
	conn, err := db.Open(db.Config{
		URL:            "sqlite::memory:",
		MaxConnections: 8,
	}, sqlite.Driver)
	if err != nil {
		t.Fatalf("db.Open(:memory:): %v", err)
	}
	defer conn.Close()

	ctx := context.Background()
	if _, err := conn.Exec(ctx, "CREATE TABLE events (id INTEGER PRIMARY KEY, happened_at DATETIME NOT NULL)"); err != nil {
		t.Fatalf("create table: %v", err)
	}

	// Verify timestamps round-trip in UTC.
	loc := time.FixedZone("ART", -3*3600)
	want := time.Date(2026, 5, 10, 14, 30, 45, 123456000, loc)
	if _, err := conn.Exec(ctx, "INSERT INTO events (id, happened_at) VALUES (?, ?)", 1, want); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var got time.Time
	if err := conn.SelectOneInto(ctx, &got, "SELECT happened_at FROM events WHERE id = 1"); err != nil {
		t.Fatalf("select: %v", err)
	}
	if !got.Equal(want) {
		t.Fatalf("timestamp = %v, want %v", got, want)
	}
	if got.Location() != time.UTC {
		t.Fatalf("timestamp location = %v, want UTC", got.Location())
	}

	// Verify :memory: keeps single connection and journal_mode=memory.
	var journal string
	if err := conn.SelectOneInto(ctx, &journal, "PRAGMA journal_mode"); err != nil || strings.ToLower(journal) != "memory" {
		t.Fatalf("journal_mode = %q, err = %v; want memory", journal, err)
	}
	var fk int
	if err := conn.SelectOneInto(ctx, &fk, "PRAGMA foreign_keys"); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, err = %v; want 1", fk, err)
	}
}

func TestDriverFailureClassification(t *testing.T) {
	conn, err := db.Open(db.Config{URL: "sqlite::memory:"}, sqlite.Driver)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	ctx := context.Background()
	schema := `
		CREATE TABLE parents (id INTEGER PRIMARY KEY, code TEXT UNIQUE NOT NULL);
		CREATE TABLE children (
			id INTEGER PRIMARY KEY,
			parent_id INTEGER NOT NULL REFERENCES parents(id),
			price INTEGER NOT NULL CHECK (price >= 0)
		);
	`
	if _, err := conn.Exec(ctx, schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := conn.Exec(ctx, "INSERT INTO parents (id, code) VALUES (1, 'A')"); err != nil {
		t.Fatalf("seed parent: %v", err)
	}

	// Unique constraint violation.
	_, err = conn.Exec(ctx, "INSERT INTO parents (id, code) VALUES (2, 'A')")
	if got := sqlite.Driver.Failure(err); got != db.UniqueViolation {
		t.Errorf("unique violation classified as %v, want UniqueViolation (err=%v)", got, err)
	}

	// Primary key violation.
	_, err = conn.Exec(ctx, "INSERT INTO parents (id, code) VALUES (1, 'B')")
	if got := sqlite.Driver.Failure(err); got != db.UniqueViolation {
		t.Errorf("pk violation classified as %v, want UniqueViolation (err=%v)", got, err)
	}

	// Foreign key violation.
	_, err = conn.Exec(ctx, "INSERT INTO children (id, parent_id, price) VALUES (1, 999, 100)")
	if got := sqlite.Driver.Failure(err); got != db.ForeignKeyViolation {
		t.Errorf("fk violation classified as %v, want ForeignKeyViolation (err=%v)", got, err)
	}

	// Check constraint violation.
	_, err = conn.Exec(ctx, "INSERT INTO children (id, parent_id, price) VALUES (1, 1, -5)")
	if got := sqlite.Driver.Failure(err); got != db.CheckViolation {
		t.Errorf("check violation classified as %v, want CheckViolation (err=%v)", got, err)
	}

	// CantOpen (non-existent parent directory).
	badConn, err := db.Open(db.Config{
		URL: "sqlite:" + filepath.Join(t.TempDir(), "missing-dir", "nope.sqlite"),
	}, sqlite.Driver)
	if err != nil {
		t.Fatalf("db.Open bad path: %v", err)
	}
	defer badConn.Close()
	_, err = badConn.Exec(ctx, "SELECT 1")
	if got := sqlite.Driver.Failure(err); got != db.ConnectionFailure {
		t.Errorf("cantopen classified as %v, want ConnectionFailure (err=%v)", got, err)
	}

	// Synthetic lock/other errors.
	cases := []struct {
		name string
		err  error
		want db.Failure
	}{
		{"busy", sqlite3.Error{Code: sqlite3.ErrBusy}, db.LockTimeout},
		{"locked", sqlite3.Error{Code: sqlite3.ErrLocked}, db.LockTimeout},
		{"busy_snapshot", sqlite3.Error{Code: sqlite3.ErrBusy, ExtendedCode: sqlite3.ErrBusySnapshot}, db.LockTimeout},
		{"cantopen_isdir", sqlite3.Error{Code: sqlite3.ErrCantOpen, ExtendedCode: sqlite3.ErrCantOpenIsDir}, db.ConnectionFailure},
		{"non_sqlite", errors.New("boom"), db.OtherFailure},
	}
	for _, tc := range cases {
		if got := sqlite.Driver.Failure(tc.err); got != tc.want {
			t.Errorf("%s: Failure() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDriverMaxConnsCapsOnlyItsOwnPool(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app.sqlite")
	for url, want := range map[string]int{
		"sqlite:" + file + "?_max_conns=1&_pragma=synchronous(NORMAL)": 1,
		"sqlite:" + file + "?_pragma=query_only(1)":                    8,
	} {
		pool, _, err := sqlite.Driver.Open(db.Config{URL: url, MaxConnections: 8})
		if err != nil {
			t.Fatal(err)
		}
		if got := pool.Stats().MaxOpenConnections; got != want {
			t.Errorf("%s: max open connections = %d, want %d", url, got, want)
		}
		pool.Close()
	}
	for _, value := range []string{"0", "-1", "one"} {
		if _, _, err := sqlite.Driver.Open(db.Config{URL: "sqlite:" + file + "?_max_conns=" + value}); err == nil {
			t.Errorf("_max_conns=%s opened, want an error", value)
		}
	}
}

// Every write waits its turn, though they hold the lock for longer in total
// than any of them would keep retrying.
func TestDriverSingleWriterQueuesWrites(t *testing.T) {
	url := "sqlite:" + filepath.Join(t.TempDir(), "app.sqlite") + "?_max_conns=1&_pragma=busy_timeout(1)"
	conn, err := db.Open(db.Config{URL: url}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := conn.Context(context.Background())
	if _, err := conn.Exec(ctx, "CREATE TABLE events (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	const writers = 20
	errs := make(chan error, writers)
	for range writers {
		go func() {
			errs <- db.Transaction(ctx, func(tx context.Context) error {
				_, err := db.Exec(tx, "INSERT INTO events DEFAULT VALUES")
				time.Sleep(5 * time.Millisecond)
				return err
			})
		}()
	}
	for range writers {
		if err := <-errs; err != nil {
			t.Errorf("write failed instead of waiting: %v", err)
		}
	}
}
