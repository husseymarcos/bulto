package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/buyervisit"
	"app/database/factories"
	"app/intent"
	"app/models"
	"app/offers"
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
	memberSelects := countTableSelects(beaconQueries, "workspace_members")
	if linkSelects != 1 || wsSelects != 0 || plSelects != 0 || memberSelects != 0 {
		t.Errorf("POST /c/{token}/events selects: catalog_links=%d workspaces=%d price_lists=%d workspace_members=%d, want 1/0/0/0\nqueries:\n%s",
			linkSelects, wsSelects, plSelects, memberSelects, strings.Join(beaconQueries, "\n"))
	}
	for _, q := range beaconQueries {
		lower := strings.ToLower(q)
		if strings.Contains(lower, "catalog_links") && (strings.Contains(lower, "workspaces") || strings.Contains(lower, "price_lists") || strings.Contains(lower, "workspace_members")) {
			t.Errorf("POST /c/{token}/events should query catalog_links alone without joining workspaces/price_lists/workspace_members, got:\n%s", q)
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

func TestQuoteSubmissionAndCachedCatalogViewQueryCount(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	if err := model.Update(ctx, &workspace, db.Values{"whatsapp_default": nil}); err != nil {
		t.Fatal(err)
	}
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	if err := model.Update(ctx, &rep, db.Values{"whatsapp_number": repWhatsApp, "active": true}); err != nil {
		t.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).
		For("product", product).State(factories.Units("Caja x12", 12, 1)))
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: workspace.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 150,
	}); err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "handoff-query-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	guest := client.NewBrowser()
	// Warm the catalog page cache.
	guest.Get("/c/handoff-query-link").AssertOK()

	startCapture()
	cached := guest.Get("/c/handoff-query-link").AssertOK()
	cachedQueries := stopCapture()
	t.Logf("GET /c/{token} (cache hit, no workspace whatsapp_default): %d queries:\n%s",
		len(cachedQueries), strings.Join(cachedQueries, "\n"))
	if got := countTableSelects(cachedQueries, "workspace_members"); got != 0 {
		t.Errorf("cache-hit GET /c/{token} ran %d workspace_members selects, want 0\nqueries:\n%s",
			got, strings.Join(cachedQueries, "\n"))
	}
	if len(cachedQueries) != 1 {
		t.Errorf("cache-hit GET /c/{token} ran %d queries, want 1\nqueries:\n%s",
			len(cachedQueries), strings.Join(cachedQueries, "\n"))
	}
	cached.AssertProp("phone_required", false)

	payload := map[string]any{
		"buyer_name":  "Ferretería Sur",
		"buyer_phone": "+54 11 5555-0000",
		"items":       []map[string]any{{"tier_id": tier.ID, "packs": 2}},
	}

	// Capture only the POST /c/{token}/quotes handler (without following the
	// redirect to GET /c/{token}).
	noRedirect := guest.WithoutRedirects()
	startCapture()
	noRedirect.PostJSON("/c/handoff-query-link/quotes", payload).AssertRedirect("/c/handoff-query-link")
	quoteQueries := stopCapture()
	t.Logf("POST /c/{token}/quotes: %d queries:\n%s", len(quoteQueries), strings.Join(quoteQueries, "\n"))
	if got := countTableSelects(quoteQueries, "workspace_members"); got != 0 {
		t.Errorf("POST /c/{token}/quotes ran %d workspace_members selects, want 0\nqueries:\n%s",
			got, strings.Join(quoteQueries, "\n"))
	}
	// 1 ResolveAvailable + savepoint + 1 offer pricing query + 1 quote insert +
	// nested savepoint + 1 event insert + 2 release savepoints = 8 (down from 9
	// before folding workspace_members into ResolveAvailable).
	if len(quoteQueries) != 8 {
		t.Errorf("POST /c/{token}/quotes ran %d queries, want 8\nqueries:\n%s",
			len(quoteQueries), strings.Join(quoteQueries, "\n"))
	}

	// Verify WhatsApp handoff phone fallback order through HTTP:
	// 1. Active rep with number wins.
	submitted := guest.PostJSON("/c/handoff-query-link/quotes", payload).AssertRedirect("/c/handoff-query-link")
	msg := submitted.Flash[string]("quote.message")
	submitted.AssertFlash("quote.whatsapp_url", waURL(t, repWhatsApp, msg))

	// 2. Inactive rep falls back to workspace default.
	const wsWhatsApp = "+54 11 4000-0000"
	if err := model.Update(ctx, &workspace, db.Values{"whatsapp_default": wsWhatsApp}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &rep, db.Values{"active": false}); err != nil {
		t.Fatal(err)
	}
	submitted = guest.PostJSON("/c/handoff-query-link/quotes", payload).AssertRedirect("/c/handoff-query-link")
	msg = submitted.Flash[string]("quote.message")
	submitted.AssertFlash("quote.whatsapp_url", waURL(t, wsWhatsApp, msg))

	// 3. Inactive rep + no workspace default -> no WhatsApp URL, phone_required=true.
	if err := model.Update(ctx, &workspace, db.Values{"whatsapp_default": nil}); err != nil {
		t.Fatal(err)
	}
	submitted = guest.PostJSON("/c/handoff-query-link/quotes", payload).AssertRedirect("/c/handoff-query-link")
	submitted.AssertProp("phone_required", true).AssertFlash("quote.whatsapp_url", nil)
}

func BenchmarkPlaceQuote(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	if err := model.Update(ctx, &rep, db.Values{"whatsapp_number": repWhatsApp, "active": true}); err != nil {
		b.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).
		For("product", product).State(factories.Units("Caja x12", 12, 1)))
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: workspace.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 150,
	}); err != nil {
		b.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "bench-place-quote-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	buyer := intent.Buyer{SessionHash: "bench-buyer-session", Unlocked: true}
	input := buyervisit.QuoteInput{
		BuyerName:  "Ferretería Sur",
		BuyerPhone: "5491155550000",
		Lines:      []offers.Line{{TierID: tier.ID, Packs: 2}},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		visit, err := buyervisit.ResolveContext(ctx, link.Token, buyer)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := visit.PlaceQuote(ctx, input); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCachedCatalogShowNoDefaultWhatsApp(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	if err := model.Update(ctx, &workspace, db.Values{"whatsapp_default": nil}); err != nil {
		b.Fatal(err)
	}
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	if err := model.Update(ctx, &rep, db.Values{"whatsapp_number": repWhatsApp, "active": true}); err != nil {
		b.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).
		For("product", product).State(factories.Units("Caja x12", 12, 1)))
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: workspace.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 150,
	}); err != nil {
		b.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "bench-cached-show-link", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	guest := client.NewBrowser()
	guest.Get("/c/bench-cached-show-link").AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		guest.Get("/c/bench-cached-show-link").AssertOK()
	}
}
