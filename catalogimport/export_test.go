package catalogimport

import (
	"context"
	"testing"

	"app/internal/spreadsheet"
)

// CountReadsForTest wraps readSheet for the duration of t and returns a pointer
// to the number of storage reads/parses performed.
func CountReadsForTest(t testing.TB) *int {
	t.Helper()
	var count int
	prev := readSheet
	readSheet = func(ctx context.Context, storagePath string) ([]spreadsheet.Row, []spreadsheet.RowError, error) {
		count++
		return prev(ctx, storagePath)
	}
	t.Cleanup(func() { readSheet = prev })
	return &count
}

// WithParsedSheetPathForTest attaches an empty parsedSheet for path onto ctx.
func WithParsedSheetPathForTest(ctx context.Context, path string) context.Context {
	return withParsedSheet(ctx, parsedSheet{path: path})
}

// WithParsedSheetForTest attaches a parsed sheet for path onto ctx.
func WithParsedSheetForTest(ctx context.Context, path string, rows []spreadsheet.Row, unread []spreadsheet.RowError) context.Context {
	return withParsedSheet(ctx, parsedSheet{path: path, rows: rows, unread: unread})
}
