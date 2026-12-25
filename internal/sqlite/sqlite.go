// Package sqlite provides a native CGo SQLite [db.Driver] backed by
// github.com/mattn/go-sqlite3, mirroring the connection, pragma, and error
// classification semantics of go.laravel.com/db/sqlite.
package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mattn/go-sqlite3"
	"go.laravel.com/db"
)

// Driver is the [db.Driver] implementation for SQLite databases.
var Driver db.Driver = sqliteDriver{}

type sqliteDriver struct{}

func (sqliteDriver) Schemes() []string {
	return []string{"sqlite"}
}

// Open creates the database file when it doesn't exist, but not its
// directory. Connections enforce foreign keys, wait up to five seconds for
// a lock, and start transactions that write with a write lock, so two
// transactions don't deadlock upgrading their locks. Times are handled in
// UTC, since SQLite compares them as text. Any _pragma=... query parameters
// from DATABASE_URL are preserved and applied on every new connection.
//
// _max_conns=N caps this pool alone, unlike DB_MAX_CONNECTIONS, which also
// caps the read pool. Give the writer _max_conns=1 when DB_READ_HOSTS serves
// the reads: SQLite takes one write at a time, and a second connection waits
// for it by sleeping up to 100ms between tries, with no queue, until it fails
// after five seconds. Waiting for the pool's one connection is first come,
// first served. A write inside a transaction must then use the transaction's
// context, or it waits for itself; the tests run on one connection too.
func (sqliteDriver) Open(cfg db.Config) (*sql.DB, db.Dialect, error) {
	rest := strings.TrimPrefix(cfg.URL[len("sqlite:"):], "//")
	path, query, _ := strings.Cut(rest, "?")

	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, 0, err
	}

	userPragmas := params["_pragma"]
	params.Del("_pragma")
	params.Del("_time_format")
	params.Del("_timezone")
	params.Del("_dqs")

	maxConns := 0
	if value := params.Get("_max_conns"); value != "" {
		maxConns, err = strconv.Atoi(value)
		if err != nil || maxConns < 1 {
			return nil, 0, fmt.Errorf("sqlite: _max_conns must be a positive number, not %q", value)
		}
	}
	params.Del("_max_conns")

	params.Set("_loc", "UTC")
	params.Set("_txlock", "immediate")

	memory := path == ":memory:"
	if !memory && !filepath.IsAbs(path) && cfg.BasePath != "" {
		path = filepath.Join(cfg.BasePath, path)
	}

	pragmas := make([]string, 0, 3+len(userPragmas))
	pragmas = append(pragmas, "busy_timeout(5000)", "foreign_keys(1)")
	if !memory {
		pragmas = append(pragmas, "journal_mode(wal)")
	}
	for _, p := range userPragmas {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			pragmas = append(pragmas, trimmed)
		}
	}

	dsn := path + "?" + params.Encode()
	conn := &connector{
		drv:     &sqlite3.SQLiteDriver{},
		dsn:     dsn,
		pragmas: pragmas,
	}

	pool := sql.OpenDB(cfg.WrapConnector(conn))
	if maxConns > 0 {
		cfg.MaxConnections = maxConns
	}
	cfg.Apply(pool)
	if memory {
		// Each connection to :memory: is a database of its own, so the pool
		// keeps one connection open for as long as it lives.
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		pool.SetConnMaxIdleTime(0)
	}

	return pool, db.SQLite, nil
}

// Code returns "": SQLite's errors have no SQLSTATE.
func (sqliteDriver) Code(error) string { return "" }

func (sqliteDriver) Failure(err error) db.Failure {
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) {
		return db.OtherFailure
	}

	switch sqliteErr.ExtendedCode {
	case sqlite3.ErrConstraintUnique, sqlite3.ErrConstraintPrimaryKey:
		return db.UniqueViolation
	case sqlite3.ErrConstraintForeignKey:
		return db.ForeignKeyViolation
	case sqlite3.ErrConstraintCheck:
		return db.CheckViolation
	case sqlite3.ErrBusySnapshot:
		return db.LockTimeout
	}

	switch sqliteErr.Code {
	case sqlite3.ErrBusy, sqlite3.ErrLocked:
		return db.LockTimeout
	case sqlite3.ErrCantOpen:
		return db.ConnectionFailure
	}

	return db.OtherFailure
}

type connector struct {
	drv     *sqlite3.SQLiteDriver
	dsn     string
	pragmas []string
}

func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	if len(c.pragmas) > 0 {
		execer, ok := conn.(driver.ExecerContext)
		if !ok {
			_ = conn.Close()
			return nil, errors.New("sqlite: driver connection does not support ExecContext")
		}
		for _, p := range c.pragmas {
			if _, err := execer.ExecContext(ctx, "PRAGMA "+p, nil); err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("sqlite: pragma %q: %w", p, err)
			}
		}
	}
	return conn, nil
}

func (c *connector) Driver() driver.Driver {
	return c.drv
}
