package catalogwrite_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/bootstrap"
	"app/catalogwrite"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func newClientWithQueryLog(t testing.TB) (*laraveltest.Client, func() []string, func()) {
	t.Helper()

	var (
		mu      sync.Mutex
		capture bool
		queries []string
	)

	options := bootstrap.Options()
	options.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
		mu.Lock()
		if capture {
			queries = append(queries, q.SQL)
		}
		mu.Unlock()
	}

	env := map[string]string{
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"BCRYPT_ROUNDS":        "4",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "memory",
		"FEATURE_STORE":        "memory",
		"INERTIA_SSR":          "false",
		"MAIL_MAILER":          "log",
		"OTEL_SDK_DISABLED":    "true",
		"QUEUE_CONNECTION":     "sync",
		"SEARCH_ENGINE":        "database",
		"SESSION_DRIVER":       "memory",
		"SMS_SENDER":           "log",
		"WORKFLOW_STORE":       "memory",
	}
	if os.Getenv("DATABASE_URL") == "" {
		env["DATABASE_URL"] = "sqlite:" + filepath.Join(t.TempDir(), "test.sqlite") + "?_pragma=synchronous(OFF)&_pragma=temp_store(MEMORY)"
	}

	client := laraveltest.New(t, options,
		laraveltest.Env(env),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("public", "local"),
	)

	start := func() {
		mu.Lock()
		queries = nil
		capture = true
		mu.Unlock()
	}
	stop := func() []string {
		mu.Lock()
		capture = false
		out := append([]string(nil), queries...)
		mu.Unlock()
		return out
	}

	return client, stop, start
}

func workspaceCatalogVersion(t testing.TB, ctx context.Context, workspaceID int64) int64 {
	t.Helper()
	row, err := db.Table("workspaces").Select("catalog_version").WhereEq("id", workspaceID).
		First[struct{ CatalogVersion int64 }](ctx)
	if err != nil {
		t.Fatalf("read catalog_version: %v", err)
	}
	return row.CatalogVersion
}

func seedCategories(t testing.TB, ctx context.Context, workspaceID int64, count int, ts time.Time) []string {
	t.Helper()
	names := make([]string, count)
	rows := make([]db.Values, count)
	for i := range count {
		name := fmt.Sprintf("Cat %03d", i+1)
		names[i] = name
		rows[i] = db.Values{
			"workspace_id": workspaceID,
			"name":         name,
			"slug":         catalogwrite.Slug(name),
			"sort_order":   int64(0),
			"created_at":   ts,
			"updated_at":   ts,
		}
	}
	if err := db.Table("categories").Insert(ctx, rows...); err != nil {
		t.Fatalf("seed categories: %v", err)
	}
	return names
}

func TestOrderCategoriesBatchUpdate(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	otherWorkspace := client.Create(factories.Workspace)
	writes := catalogwrite.New(workspace.ID)

	oldTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	names := seedCategories(t, ctx, workspace.ID, 30, oldTime)
	seedCategories(t, ctx, otherWorkspace.ID, 1, oldTime)

	// Reorder all 30 categories in reverse: 1 SELECT + 1 batched UPDATE = 2 queries.
	reversed := slices.Clone(names)
	slices.Reverse(reversed)

	versionBefore := workspaceCatalogVersion(t, ctx, workspace.ID)
	startCapture()
	if err := writes.OrderCategories(ctx, reversed); err != nil {
		t.Fatalf("OrderCategories: %v", err)
	}
	queries := stopCapture()

	if len(queries) != 2 {
		t.Fatalf("OrderCategories(30 changed) executed %d queries, want 2:\n%v", len(queries), queries)
	}

	versionAfter := workspaceCatalogVersion(t, ctx, workspace.ID)
	if versionAfter <= versionBefore {
		t.Fatalf("catalog_version = %d, want > %d", versionAfter, versionBefore)
	}

	got, err := model.Query[models.Category]().
		WhereEq("workspace_id", workspace.ID).
		OrderByRaw(catalogwrite.CategoryOrder).
		Get(ctx)
	if err != nil {
		t.Fatalf("load ordered categories: %v", err)
	}
	if len(got) != len(reversed) {
		t.Fatalf("len(categories) = %d, want %d", len(got), len(reversed))
	}
	for i, cat := range got {
		if cat.Name != reversed[i] || cat.SortOrder != int64(i+1) {
			t.Fatalf("category[%d] = (%q, sort_order=%d), want (%q, %d)", i, cat.Name, cat.SortOrder, reversed[i], i+1)
		}
		if !cat.UpdatedAt.After(oldTime) {
			t.Fatalf("category[%d].UpdatedAt = %v, want after %v", i, cat.UpdatedAt, oldTime)
		}
	}

	// Other workspace's category must remain untouched.
	otherCat, err := model.Query[models.Category]().WhereEq("workspace_id", otherWorkspace.ID).Sole(ctx)
	if err != nil {
		t.Fatalf("load other workspace category: %v", err)
	}
	if otherCat.SortOrder != 0 || !otherCat.UpdatedAt.Equal(oldTime) {
		t.Fatalf("other workspace category mutated: sort_order=%d updated_at=%v", otherCat.SortOrder, otherCat.UpdatedAt)
	}

	// Re-applying the exact same order changes 0 rows: 1 SELECT, 0 UPDATEs, catalog_version unchanged.
	startCapture()
	if err := writes.OrderCategories(ctx, reversed); err != nil {
		t.Fatalf("OrderCategories no-op: %v", err)
	}
	noopQueries := stopCapture()
	if len(noopQueries) != 1 {
		t.Fatalf("OrderCategories(0 changed) executed %d queries, want 1:\n%v", len(noopQueries), noopQueries)
	}
	if v := workspaceCatalogVersion(t, ctx, workspace.ID); v != versionAfter {
		t.Fatalf("catalog_version after no-op = %d, want unchanged %d", v, versionAfter)
	}

	// Partial reorder: swap only 2 categories, leaving the other 28 untouched.
	partial := []string{reversed[20], reversed[5]}
	startCapture()
	if err := writes.OrderCategories(ctx, partial); err != nil {
		t.Fatalf("OrderCategories partial: %v", err)
	}
	partialQueries := stopCapture()
	if len(partialQueries) != 2 {
		t.Fatalf("OrderCategories(partial) executed %d queries, want 2:\n%v", len(partialQueries), partialQueries)
	}
	gotPartial, err := model.Query[models.Category]().
		WhereEq("workspace_id", workspace.ID).
		OrderByRaw(catalogwrite.CategoryOrder).
		Get(ctx)
	if err != nil {
		t.Fatalf("load partial ordered categories: %v", err)
	}
	if gotPartial[5].Name != reversed[20] || gotPartial[20].Name != reversed[5] {
		t.Fatalf("partial swap failed: [5]=%q [20]=%q, want %q and %q",
			gotPartial[5].Name, gotPartial[20].Name, reversed[20], reversed[5])
	}
	if gotPartial[0].Name != reversed[0] || gotPartial[29].Name != reversed[29] {
		t.Fatalf("unmentioned categories moved: [0]=%q [29]=%q", gotPartial[0].Name, gotPartial[29].Name)
	}
}

func TestOrderCategoriesChunksLargeCatalog(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	writes := catalogwrite.New(workspace.ID)

	oldTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	names := seedCategories(t, ctx, workspace.ID, 250, oldTime)

	reversed := slices.Clone(names)
	slices.Reverse(reversed)

	versionBefore := workspaceCatalogVersion(t, ctx, workspace.ID)
	startCapture()
	if err := writes.OrderCategories(ctx, reversed); err != nil {
		t.Fatalf("OrderCategories(250): %v", err)
	}
	queries := stopCapture()

	// 1 SELECT + 2 UPDATE chunks (200 + 50) = 3 queries.
	if len(queries) != 3 {
		t.Fatalf("OrderCategories(250 changed) executed %d queries, want 3:\n%v", len(queries), queries)
	}
	if v := workspaceCatalogVersion(t, ctx, workspace.ID); v <= versionBefore {
		t.Fatalf("catalog_version = %d, want > %d", v, versionBefore)
	}

	got, err := model.Query[models.Category]().
		WhereEq("workspace_id", workspace.ID).
		OrderByRaw(catalogwrite.CategoryOrder).
		Get(ctx)
	if err != nil {
		t.Fatalf("load 250 ordered categories: %v", err)
	}
	if len(got) != 250 {
		t.Fatalf("len(categories) = %d, want 250", len(got))
	}
	for i, cat := range got {
		if cat.Name != reversed[i] || cat.SortOrder != int64(i+1) {
			t.Fatalf("category[%d] = (%q, sort_order=%d), want (%q, %d)", i, cat.Name, cat.SortOrder, reversed[i], i+1)
		}
		if !cat.UpdatedAt.After(oldTime) {
			t.Fatalf("category[%d].UpdatedAt = %v, want after %v", i, cat.UpdatedAt, oldTime)
		}
	}
}

// SaveCategory writes directly and lets the (workspace_id, slug) unique
// constraint reject a taken slug: one statement per save, no Exists
// pre-check. Neither the create nor the update can trip the other
// (workspace_id, id) unique, so any unique violation from the write is a
// slug conflict.
func TestSaveCategoryMapsSlugConflictToErrSlugInUse(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	writes := catalogwrite.New(workspace.ID)

	startCapture()
	cocina, err := writes.SaveCategory(ctx, models.Category{}, "Cocina", "COCINA")
	createQueries := stopCapture()
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	if cocina.Slug != "cocina" {
		t.Fatalf("created slug = %q, want %q (normalized)", cocina.Slug, "cocina")
	}
	if len(createQueries) != 1 {
		t.Fatalf("SaveCategory create executed %d queries, want 1:\n%v", len(createQueries), createQueries)
	}

	bazar, err := writes.SaveCategory(ctx, models.Category{}, "Bazar", "bazar")
	if err != nil {
		t.Fatalf("create second category: %v", err)
	}

	// Updating a category's slug onto another category's slug in the same
	// workspace maps the unique violation from the UPDATE to ErrSlugInUse.
	if _, err := writes.SaveCategory(ctx, bazar, "Bazar", "COCINA"); !errors.Is(err, catalogwrite.ErrSlugInUse) {
		t.Fatalf("update onto taken slug err = %v, want ErrSlugInUse", err)
	}
	stored, err := model.Query[models.Category]().WhereEq("id", bazar.ID).Sole(ctx)
	if err != nil {
		t.Fatalf("load category after rejected update: %v", err)
	}
	if stored.Slug != "bazar" {
		t.Fatalf("stored slug after rejected update = %q, want %q", stored.Slug, "bazar")
	}

	// Keeping its own slug is not a conflict, and the update is one query.
	startCapture()
	updated, err := writes.SaveCategory(ctx, cocina, "Cocina renovada", "cocina")
	updateQueries := stopCapture()
	if err != nil {
		t.Fatalf("update keeping own slug: %v", err)
	}
	if updated.Name != "Cocina renovada" || updated.Slug != "cocina" {
		t.Fatalf("updated category = (%q, %q), want (%q, %q)", updated.Name, updated.Slug, "Cocina renovada", "cocina")
	}
	if len(updateQueries) != 1 {
		t.Fatalf("SaveCategory update executed %d queries, want 1:\n%v", len(updateQueries), updateQueries)
	}
}

func BenchmarkOrderCategories(b *testing.B) {
	const numCategories = 50
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	writes := catalogwrite.New(workspace.ID)
	ctx := client.Context()

	forward := seedCategories(b, ctx, workspace.ID, numCategories, time.Now().UTC())
	reverse := slices.Clone(forward)
	slices.Reverse(reverse)

	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		order := forward
		if i%2 == 1 {
			order = reverse
		}
		i++
		if err := writes.OrderCategories(ctx, order); err != nil {
			b.Fatal(err)
		}
	}
}
