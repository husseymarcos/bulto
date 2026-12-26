package sqlutil

import (
	"strconv"
	"strings"

	"go.laravel.com/db"
)

// RebindPlaceholders rewrites ? placeholders to $1, $2, and so on for
// PostgreSQL, leaving question marks inside quotes and ?? escapes alone.
func RebindPlaceholders(dialect db.Dialect, query string) string {
	if dialect != db.Postgres || !strings.Contains(query, "?") {
		return query
	}
	var out strings.Builder
	out.Grow(len(query) + 16)
	n := 0
	var quote byte
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '?' && i+1 < len(query) && query[i+1] == '?':
			out.WriteByte('?')
			i++
			continue
		case c == '?':
			n++
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(n))
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}
