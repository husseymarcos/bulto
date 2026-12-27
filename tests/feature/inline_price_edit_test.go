package feature_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/bootstrap"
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

func countTableSelects(queries []string, table string) int {
	n := 0
	needle := "from " + table
	quoted := `from "` + table + `"`
	for _, q := range queries {
		// Raw SQL literals may be indented, so trim before matching.
		lower := strings.ToLower(strings.TrimSpace(q))
		if strings.HasPrefix(lower, "select ") && (strings.Contains(lower, needle) || strings.Contains(lower, quoted)) {
			n++
		}
	}
	return n
}

func countTableUpdates(queries []string, table string) int {
	n := 0
	needle := "update " + table
	quoted := `update "` + table + `"`
	for _, q := range queries {
		lower := strings.ToLower(strings.TrimSpace(q))
		if strings.HasPrefix(lower, "update ") && (strings.Contains(lower, needle) || strings.Contains(lower, quoted)) {
			n++
		}
	}
	return n
}

func TestInlinePriceEditAvoidsDuplicateLookups(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User).WithoutRedirects()

	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product), func(pt *models.PackagingTier) {
		pt.Label = "Caja x12"
		pt.UnitsPerPack = 12
	})

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)

	// 1. Insert unit_price.
	startCapture()
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "850"}).AssertRedirectBack()
	insertQueries := stopCapture()
	t.Logf("unit_price insert: %d total queries (price_lists=%d, packaging_tiers=%d)",
		len(insertQueries), countTableSelects(insertQueries, "price_lists"), countTableSelects(insertQueries, "packaging_tiers"))
	if got := countTableSelects(insertQueries, "price_lists"); got != 1 {
		t.Errorf("unit_price insert queried price_lists %d times, want 1\nqueries:\n%s", got, strings.Join(insertQueries, "\n"))
	}
	// The tier rides the single price_lists JOIN statement now, so the
	// substring counter sees it under price_lists, not packaging_tiers.
	if got := countTableSelects(insertQueries, "packaging_tiers"); got != 0 {
		t.Errorf("unit_price insert queried packaging_tiers %d times, want 0 (tier folded into the price_lists join)\nqueries:\n%s", got, strings.Join(insertQueries, "\n"))
	}

	// 2. Update with pack_price.
	startCapture()
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"pack_price": "1200"}).AssertRedirectBack()
	packQueries := stopCapture()
	t.Logf("pack_price update: %d total queries (price_lists=%d, packaging_tiers=%d)",
		len(packQueries), countTableSelects(packQueries, "price_lists"), countTableSelects(packQueries, "packaging_tiers"))
	if got := countTableSelects(packQueries, "price_lists"); got != 1 {
		t.Errorf("pack_price update queried price_lists %d times, want 1\nqueries:\n%s", got, strings.Join(packQueries, "\n"))
	}
	if got := countTableSelects(packQueries, "packaging_tiers"); got != 0 {
		t.Errorf("pack_price update queried packaging_tiers %d times, want 0 (tier folded into the price_lists join)\nqueries:\n%s", got, strings.Join(packQueries, "\n"))
	}
	item, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", workspace.ID).WhereEq("price_list_id", list.ID).WhereEq("packaging_tier_id", tier.ID).
		Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if item.UnitPriceCents != 10000 || item.PackPriceCents == nil || *item.PackPriceCents != 120000 {
		t.Fatalf("pack_price stored (%d, %v), want (10000, 120000)", item.UnitPriceCents, item.PackPriceCents)
	}

	// 3. Clear price.
	startCapture()
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": ""}).AssertRedirectBack()
	clearQueries := stopCapture()
	t.Logf("clear price: %d total queries (price_lists=%d, packaging_tiers=%d)",
		len(clearQueries), countTableSelects(clearQueries, "price_lists"), countTableSelects(clearQueries, "packaging_tiers"))
	if got := countTableSelects(clearQueries, "price_lists"); got != 1 {
		t.Errorf("clear price queried price_lists %d times, want 1\nqueries:\n%s", got, strings.Join(clearQueries, "\n"))
	}
	if got := countTableSelects(clearQueries, "packaging_tiers"); got != 0 {
		t.Errorf("clear price queried packaging_tiers %d times, want 0 (tier folded into the price_lists join)\nqueries:\n%s", got, strings.Join(clearQueries, "\n"))
	}
}

func TestInlinePriceEditReturns404Before422(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product))

	otherList := client.Create(factories.PriceList)
	otherTier := client.Create(factories.PackagingTier)

	invalidPayloads := []map[string]any{
		{},
		{"unit_price": "not-a-price"},
	}

	for _, payload := range invalidPayloads {
		// Nonexistent list returns 404 before 422.
		client.PutJSON(fmt.Sprintf("%s/price-lists/999999/prices/%d", base, tier.ID), payload).AssertNotFound()
		// Foreign workspace list returns 404 before 422.
		client.PutJSON(fmt.Sprintf("%s/price-lists/%d/prices/%d", base, otherList.ID, tier.ID), payload).AssertNotFound()
		// Nonexistent tier returns 404 before 422.
		client.PutJSON(fmt.Sprintf("%s/price-lists/%d/prices/999999", base, list.ID), payload).AssertNotFound()
		// Foreign workspace tier returns 404 before 422.
		client.PutJSON(fmt.Sprintf("%s/price-lists/%d/prices/%d", base, list.ID, otherTier.ID), payload).AssertNotFound()
		// Valid list + tier still returns 422 for invalid payload.
		client.PutJSON(fmt.Sprintf("%s/price-lists/%d/prices/%d", base, list.ID, tier.ID), payload).AssertUnprocessable()
	}
}

func BenchmarkInlinePriceEdit(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User).WithoutRedirects()

	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product))

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)
	client.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "100"}).AssertRedirectBack()

	payloads := []map[string]any{
		{"unit_price": "250,50"},
		{"unit_price": "300,00"},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		client.From(pricesURL).PutJSON(priceURL, payloads[i%len(payloads)]).AssertRedirectBack()
	}
}
