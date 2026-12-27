package catalogimport

import (
	"errors"
	"fmt"
	"testing"

	"app/internal/spreadsheet"
)

func TestSheetCacheStoreHitEvict(t *testing.T) {
	path := "imports/cache-test-hit.csv"
	t.Cleanup(func() { evictCachedSheet(path) })

	if _, ok := cachedSheet(path); ok {
		t.Fatal("cache hit before any store")
	}
	rows := []spreadsheet.Row{{SKU: "FOC-1"}}
	cacheSheet(parsedSheet{path: path, rows: rows})
	got, ok := cachedSheet(path)
	if !ok || len(got.rows) != 1 || got.rows[0].SKU != "FOC-1" {
		t.Fatalf("cachedSheet = %+v, %v; want the stored sheet", got, ok)
	}

	evictCachedSheet(path)
	if _, ok := cachedSheet(path); ok {
		t.Fatal("cache hit after evict")
	}
}

func TestSheetCacheRefusesUnusableSheets(t *testing.T) {
	cacheSheet(parsedSheet{path: "", rows: []spreadsheet.Row{{SKU: "X-1"}}})
	if _, ok := cachedSheet(""); ok {
		t.Fatal("sheet with no path was cached")
	}

	path := "imports/cache-test-err.csv"
	t.Cleanup(func() { evictCachedSheet(path) })
	cacheSheet(parsedSheet{path: path, err: errors.New("boom")})
	if _, ok := cachedSheet(path); ok {
		t.Fatal("sheet with an error was cached")
	}
}

func TestSheetCacheBoundStartsOver(t *testing.T) {
	paths := make([]string, 0, maxCachedSheets+2)
	for i := range maxCachedSheets + 1 {
		path := fmt.Sprintf("imports/cache-test-bound-%d.csv", i)
		paths = append(paths, path)
		cacheSheet(parsedSheet{path: path, rows: []spreadsheet.Row{{SKU: "X-1"}}})
	}
	t.Cleanup(func() {
		for _, path := range paths {
			evictCachedSheet(path)
		}
	})

	sheetCache.Lock()
	size := len(sheetCache.sheets)
	sheetCache.Unlock()
	if size > maxCachedSheets {
		t.Fatalf("cache holds %d sheets, want at most %d", size, maxCachedSheets)
	}
	if _, ok := cachedSheet(paths[len(paths)-1]); !ok {
		t.Fatal("most recent sheet missing after bound was hit")
	}
}
