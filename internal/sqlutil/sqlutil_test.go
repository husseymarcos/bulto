package sqlutil

import (
	"testing"

	"go.laravel.com/db"
)

// RebindPlaceholders numbers ? placeholders for PostgreSQL ($1, $2...),
// leaves other dialects untouched, and skips question marks inside
// quotes and the ?? escape.
func TestRebindPlaceholders(t *testing.T) {
	cases := []struct {
		name    string
		dialect db.Dialect
		query   string
		want    string
	}{
		{"postgres numbers", db.Postgres, "select * from t where a = ? and b in (?, ?)", "select * from t where a = $1 and b in ($2, $3)"},
		{"postgres quoted question mark", db.Postgres, "select '?' , ? from t where a = ?", "select '?' , $1 from t where a = $2"},
		{"postgres escaped question mark", db.Postgres, "select ?? , ?", "select ? , $1"},
		{"sqlite untouched", db.SQLite, "select * from t where a = ?", "select * from t where a = ?"},
		{"no placeholders", db.Postgres, "select 1", "select 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RebindPlaceholders(tc.dialect, tc.query); got != tc.want {
				t.Fatalf("RebindPlaceholders(%v, %q) = %q, want %q", tc.dialect, tc.query, got, tc.want)
			}
		})
	}
}
