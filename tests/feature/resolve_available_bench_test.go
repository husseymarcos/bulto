package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/sharelinks"
	"app/tests"
)

func TestResolveAvailableAndBeaconQueryCount(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))

	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "query-count-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	startCapture()
	resolved, ok, err := sharelinks.ResolveAvailable(ctx, link.Token)
	resolveQueries := stopCapture()
	if err != nil || !ok {
		t.Fatalf("ResolveAvailable = ok %v, err %v, want available", ok, err)
	}
	if resolved.Link.ID != link.ID || resolved.Workspace.ID != workspace.ID || resolved.PriceList.ID != list.ID {
		t.Fatalf("resolved = %+v", resolved)
	}
	t.Logf("ResolveAvailable: %d queries:\n%s", len(resolveQueries), strings.Join(resolveQueries, "\n"))
	if len(resolveQueries) != 1 {
		t.Errorf("ResolveAvailable ran %d queries, want 1\nqueries:\n%s", len(resolveQueries), strings.Join(resolveQueries, "\n"))
	}

	guest := client.NewBrowser()
	guest.Get("/c/query-count-link").AssertOK()

	// Warm deduplicated event so the beacon runs only resolution + dedup lookup.
	guest.PostJSON("/c/query-count-link/events", beacon("link_open", nil)).AssertNoContent()

	startCapture()
	guest.PostJSON("/c/query-count-link/events", beacon("link_open", nil)).AssertNoContent()
	beaconQueries := stopCapture()
	t.Logf("POST /c/{token}/events (deduped link_open): %d queries:\n%s", len(beaconQueries), strings.Join(beaconQueries, "\n"))

	linkSelects := countTableSelects(beaconQueries, "catalog_links")
	wsSelects := countTableSelects(beaconQueries, "workspaces")
	plSelects := countTableSelects(beaconQueries, "price_lists")
	if linkSelects != 1 || wsSelects != 0 || plSelects != 0 {
		t.Errorf("POST /c/{token}/events selects: catalog_links=%d workspaces=%d price_lists=%d, want 1/0/0\nqueries:\n%s",
			linkSelects, wsSelects, plSelects, strings.Join(beaconQueries, "\n"))
	}
	for _, q := range beaconQueries {
		lower := strings.ToLower(q)
		if strings.Contains(lower, "catalog_links") && (strings.Contains(lower, "workspaces") || strings.Contains(lower, "price_lists")) {
			t.Errorf("POST /c/{token}/events should query catalog_links alone without joining workspaces/price_lists, got:\n%s", q)
		}
	}

	// Verify unavailable tokens (missing, inactive, expired) return 404.
	past := time.Now().Add(-time.Hour)
	expired := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "query-count-expired", Title: "Vencido", Scope: models.ScopeFull, Active: true, ExpiresAt: &past,
	}
	if err := model.Create(ctx, &expired); err != nil {
		t.Fatal(err)
	}
	inactive := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "query-count-inactive", Title: "Inactivo", Scope: models.ScopeFull, Active: false,
	}
	if err := model.Create(ctx, &inactive); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{"query-count-missing", expired.Token, inactive.Token} {
		guest.PostJSON("/c/"+tok+"/events", beacon("link_open", nil)).AssertNotFound()
	}
}

func BenchmarkResolveAvailable(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))

	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "bench-resolve-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		resolved, ok, err := sharelinks.ResolveAvailable(ctx, link.Token)
		if err != nil || !ok || resolved.Link.ID != link.ID {
			b.Fatalf("ResolveAvailable = ok %v, err %v", ok, err)
		}
	}
}

func BenchmarkCatalogEventBeacon(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))

	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "bench-beacon-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	guest := client.NewBrowser()
	guest.Get("/c/bench-beacon-link").AssertOK()
	payload := beacon("link_open", nil)
	guest.PostJSON("/c/bench-beacon-link/events", payload).AssertNoContent()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i > 0 && i%100 == 0 {
			b.StopTimer()
			if err := cache.Flush(ctx); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
		guest.PostJSON("/c/bench-beacon-link/events", payload).AssertNoContent()
	}
}
