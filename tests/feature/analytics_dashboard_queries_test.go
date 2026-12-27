package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/intent"
	"app/models"
)

func TestDashboardAndAnalyticsQueryCounts(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	rep := c.Create(factories.WorkspaceMember.Recycle(workspace))
	otherRep := c.Create(factories.WorkspaceMember.Recycle(workspace))
	list := c.Create(factories.PriceList.Recycle(workspace))

	products := make([]models.Product, 25)
	for i := range products {
		products[i] = c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("QSKU-%03d", i)
			p.Name = fmt.Sprintf("Query Product %03d", i)
		})
	}

	repLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = rep.ID
		l.CreatedByMember = &rep
		l.Token = "q-rep-link"
		l.Title = "Rep Catalog"
		l.ClientLabel = new("Cliente Rep")
	})
	otherLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = otherRep.ID
		l.CreatedByMember = &otherRep
		l.Token = "q-other-link"
		l.Title = "Other Catalog"
		l.ClientLabel = new("Cliente Otro")
	})

	now := time.Now().UTC()
	seedEv := func(link models.CatalogLink, prod *models.Product, typ models.EventType, sess string, at time.Time) {
		ev := models.CatalogEvent{
			WorkspaceID:   workspace.ID,
			CatalogLinkID: link.ID,
			EventType:     typ,
			SessionHash:   sess,
			OccurredAt:    at,
		}
		if prod != nil {
			ev.ProductID = &prod.ID
		}
		ev.Metadata.V = map[string]string{}
		if err := model.Create(ctx, &ev); err != nil {
			t.Fatal(err)
		}
	}

	seedEv(repLink, nil, models.EventLinkOpen, "s-cur-1", now.Add(-2*time.Hour))
	seedEv(repLink, nil, models.EventLinkOpen, "s-prev-1", now.AddDate(0, 0, -9))
	seedEv(otherLink, nil, models.EventLinkOpen, "s-other-1", now.Add(-time.Hour))
	// Products 0..14: 1 view + 1 quote each; products 15..19: 5 views + 0 quotes;
	// products 20..24: 0 views + 1 quote (must be dropped before querying products).
	for i := range 15 {
		seedEv(repLink, &products[i], models.EventProductView, fmt.Sprintf("pv-%d", i), now.Add(-time.Duration(i+1)*time.Minute))
	}
	for i := 15; i < 20; i++ {
		for v := range 5 {
			seedEv(otherLink, &products[i], models.EventProductView, fmt.Sprintf("zq-%d-%d", i, v), now.Add(-time.Duration(i+v)*time.Minute))
		}
	}

	var quotedItems []models.QuoteItem
	for i := range 15 {
		quotedItems = append(quotedItems, models.QuoteItem{ProductID: products[i].ID, SKU: products[i].SKU, Name: products[i].Name})
	}
	for i := 20; i < 25; i++ {
		quotedItems = append(quotedItems, models.QuoteItem{ProductID: products[i].ID, SKU: products[i].SKU, Name: products[i].Name})
	}
	c.Create(factories.QuoteRequest.For("catalog_link", repLink), func(q *models.QuoteRequest) {
		q.RepMemberID = rep.ID
		q.BuyerName = ""
		q.Status = models.QuoteNew
		q.TotalCents = 25_000
		q.CreatedAt = now.Add(-30 * time.Minute)
		q.Items.V = quotedItems
	})
	c.Create(factories.QuoteRequest.For("catalog_link", otherLink), func(q *models.QuoteRequest) {
		q.RepMemberID = otherRep.ID
		q.Status = models.QuoteContacted
		q.TotalCents = 40_000
		q.CreatedAt = now.AddDate(0, 0, -8)
	})

	base := fmt.Sprintf("/admin/%d", workspace.ID)
	adminClient := c.ActingAs(admin.User)
	repClient := c.ActingAs(rep.User)

	findTableQueries := func(qs []string, table string) []string {
		var out []string
		needle := `from "` + table + `"`
		for _, q := range qs {
			if strings.Contains(strings.ToLower(q), needle) {
				out = append(out, q)
			}
		}
		return out
	}

	t.Run("Dashboard Admin", func(t *testing.T) {
		start()
		adminClient.Get(base).AssertOK()
		qs := stop()
		if got := countTableSelects(qs, "daily_sessions"); got != 1 {
			t.Errorf("daily_sessions selects = %d, want 1\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		for _, table := range []string{"daily_sessions", "daily_event_counts", "daily_quote_rollups"} {
			for _, q := range findTableQueries(qs, table) {
				if strings.Contains(strings.ToLower(q), "catalog_link_id") && strings.Contains(strings.ToLower(q), " in (") {
					t.Errorf("unfiltered admin dashboard query on %s still has catalog_link_id IN (...): %s", table, q)
				}
			}
		}
		if len(qs) > 14 {
			t.Errorf("Dashboard Admin ran %d queries, want <= 14\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
		}
	})

	t.Run("Dashboard Rep", func(t *testing.T) {
		start()
		repClient.Get(base).AssertOK().
			AssertProp("selling.new_quotes.0.link_title", "Rep Catalog").
			AssertProp("selling.new_quotes.0.buyer_label", "Cliente Rep")
		qs := stop()
		if got := countTableSelects(qs, "daily_sessions"); got != 1 {
			t.Errorf("daily_sessions selects = %d, want 1\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		if got := countTableSelects(qs, "catalog_links"); got != 1 {
			t.Errorf("catalog_links selects = %d, want 1 (LatestUnanswered must reuse loaded links)\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		if got := countTableSelects(qs, "users"); got != 0 {
			t.Errorf("users selects = %d, want 0 (rep dashboard skips created_by_member.user)\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		for _, table := range []string{"daily_sessions", "daily_event_counts", "daily_quote_rollups"} {
			for _, q := range findTableQueries(qs, table) {
				if !strings.Contains(strings.ToLower(q), `"catalog_link_id" in (`) {
					t.Errorf("rep dashboard query on %s missing catalog_link_id IN (...): %s", table, q)
				}
			}
		}
		if len(qs) > 10 {
			t.Errorf("Dashboard Rep ran %d queries, want <= 10\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
		}
	})

	t.Run("Analytics Admin unfiltered", func(t *testing.T) {
		start()
		adminClient.Get(base + "/analytics").AssertOK()
		qs := stop()
		if got := countTableSelects(qs, "catalog_links"); got != 1 {
			t.Errorf("catalog_links selects = %d, want 1 (recent must reuse loaded links)\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		for _, q := range findTableQueries(qs, "products") {
			if strings.Contains(strings.ToLower(q), `"products".*`) {
				t.Errorf("analytics queried full product rows instead of narrow select: %s", q)
			}
		}
		for _, table := range []string{"daily_sessions", "daily_event_counts", "daily_quote_rollups", "daily_product_views", "daily_product_quotes", "catalog_events"} {
			for _, q := range findTableQueries(qs, table) {
				if strings.Contains(strings.ToLower(q), `"catalog_link_id" in (`) {
					t.Errorf("unfiltered admin analytics query on %s still has catalog_link_id IN (...): %s", table, q)
				}
			}
		}
		if len(qs) > 16 {
			t.Errorf("Analytics Admin unfiltered ran %d queries, want <= 16\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
		}
	})

	t.Run("Analytics Admin filtered by link_id", func(t *testing.T) {
		start()
		adminClient.Get(fmt.Sprintf("%s/analytics?link_id=%d", base, repLink.ID)).AssertOK()
		qs := stop()
		if got := countTableSelects(qs, "catalog_links"); got != 1 {
			t.Errorf("catalog_links selects = %d, want 1\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		for _, table := range []string{"daily_sessions", "daily_event_counts", "daily_quote_rollups", "daily_product_views", "daily_product_quotes", "catalog_events"} {
			for _, q := range findTableQueries(qs, table) {
				if !strings.Contains(strings.ToLower(q), `"catalog_link_id" in (`) {
					t.Errorf("filtered admin analytics query on %s missing catalog_link_id IN (...): %s", table, q)
				}
			}
		}
		if len(qs) > 16 {
			t.Errorf("Analytics Admin filtered ran %d queries, want <= 16\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
		}
	})

	t.Run("Analytics Rep", func(t *testing.T) {
		start()
		repClient.Get(base+"/analytics").AssertOK().
			AssertProp("recent.0.product_sku", products[0].SKU).
			AssertProp("recent.0.product_name", products[0].Name)
		qs := stop()
		if got := countTableSelects(qs, "catalog_links"); got != 1 {
			t.Errorf("catalog_links selects = %d, want 1\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		if got := countTableSelects(qs, "users"); got != 0 {
			t.Errorf("users selects = %d, want 0 (rep analytics skips m.members)\nqueries:\n%s", got, strings.Join(qs, "\n"))
		}
		t.Logf("rep analytics: %d total queries, %d event queries, %d product lookups", len(qs), countTableSelects(qs, "catalog_events"), countTableSelects(qs, "products"))
		if got := countTableSelects(qs, "products"); got != 0 {
			t.Errorf("rep analytics ran %d extra product queries for the recent feed", got)
		}
		for _, table := range []string{"daily_sessions", "daily_event_counts", "daily_quote_rollups", "catalog_events"} {
			for _, q := range findTableQueries(qs, table) {
				if !strings.Contains(strings.ToLower(q), `"catalog_link_id" in (`) {
					t.Errorf("rep analytics query on %s missing catalog_link_id IN (...): %s", table, q)
				}
			}
		}
		if len(qs) > 11 {
			t.Errorf("Analytics Rep ran %d queries, want <= 11\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
		}
	})
}

func TestProductActivityPreselectionPreservesZeroQuoteAndTies(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	rep := c.Create(factories.WorkspaceMember.Recycle(workspace))
	list := c.Create(factories.PriceList.Recycle(workspace))
	link := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = rep.ID
		l.CreatedByMember = &rep
		l.Token = "preselect-link"
	})

	loc := intent.Location()
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, loc)
	today := intent.DayStart(now)
	at := today.Add(2 * time.Hour).UTC()

	// Seed 35 products:
	// - 0..8 (9 products): 30..22 views, 1 quote each (strictly in TopProducts)
	// - 9..11 (3 products): tied at 20 views, 1 quote each (10th place tie in TopProducts; SKUs Z, A, M)
	// - 12..13 (2 products): 18..17 views, 1 quote each (below TopProducts cutoff, quoted -> must be excluded)
	// - 14..22 (9 products): 16..8 views, 0 quotes each (strictly in ZeroQuoteProducts)
	// - 23..25 (3 products): tied at 7 views, 0 quotes each (10th place tie in ZeroQuoteProducts; SKUs Z, A, M)
	// - 26..29 (4 products): 5 views, 0 quotes each (below ZeroQuoteProducts cutoff -> must be excluded)
	// - 30..34 (5 products): 0 views, 2 quotes each (zero views -> must be excluded)
	skus := make([]string, 35)
	for i := range skus {
		skus[i] = fmt.Sprintf("P-%02d", i)
	}
	skus[9], skus[10], skus[11] = "TIE-TOP-Z", "TIE-TOP-A", "TIE-TOP-M"
	skus[23], skus[24], skus[25] = "TIE-ZERO-Z", "TIE-ZERO-A", "TIE-ZERO-M"

	products := make([]models.Product, 35)
	for i := range products {
		products[i] = c.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = skus[i]
			p.Name = "Product " + skus[i]
		})
	}

	viewCounts := map[int]int{}
	for i := 0; i <= 8; i++ {
		viewCounts[i] = 30 - i
	}
	viewCounts[9], viewCounts[10], viewCounts[11] = 20, 20, 20
	viewCounts[12], viewCounts[13] = 18, 17
	for i := 14; i <= 22; i++ {
		viewCounts[i] = 16 - (i - 14)
	}
	viewCounts[23], viewCounts[24], viewCounts[25] = 7, 7, 7
	for i := 26; i <= 29; i++ {
		viewCounts[i] = 5
	}

	var events []models.CatalogEvent
	for idx, n := range viewCounts {
		for v := range n {
			id := products[idx].ID
			ev := models.CatalogEvent{
				WorkspaceID:   workspace.ID,
				CatalogLinkID: link.ID,
				ProductID:     &id,
				EventType:     models.EventProductView,
				SessionHash:   fmt.Sprintf("p%d-v%d", idx, v),
				OccurredAt:    at,
			}
			ev.Metadata.V = map[string]string{}
			events = append(events, ev)
		}
	}
	if err := model.InsertMany(ctx, events); err != nil {
		t.Fatal(err)
	}

	// Quote products 0..13 and 30..34.
	var quotedItems []models.QuoteItem
	for i := 0; i <= 13; i++ {
		quotedItems = append(quotedItems, models.QuoteItem{ProductID: products[i].ID, SKU: products[i].SKU, Name: products[i].Name})
	}
	for i := 30; i <= 34; i++ {
		quotedItems = append(quotedItems, models.QuoteItem{ProductID: products[i].ID, SKU: products[i].SKU, Name: products[i].Name})
	}
	c.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.RepMemberID = rep.ID
		q.CreatedAt = at
		q.UpdatedAt = at
		q.Items.V = quotedItems
	})

	rng, err := intent.ParseRange(today.AddDate(0, 0, -7).Format(time.DateOnly), today.Format(time.DateOnly), now)
	if err != nil {
		t.Fatal(err)
	}

	links := []models.CatalogLink{link}
	// Verify exact parity with oracle (both TopProducts and ZeroQuoteProducts + SKU tie-breaking).
	assertMatchesOracle(t, ctx, "preselect-default", admin, links, rng, now)

	// Verify AllWorkspaceLinks() also matches oracle and queries only the 24 candidate IDs (12 top+ties + 12 zero+ties),
	// excluding the 2 below-cutoff quoted, 4 below-cutoff zero-quote, and 5 zero-view products.
	start()
	report, err := intent.NewMetrics(admin, links).AllWorkspaceLinks().Analytics(ctx, rng)
	qs := stop()
	if err != nil {
		t.Fatal(err)
	}
	want := newOracle(t, ctx, admin, links).analytics(rng)
	assertJSONEqual(t, "preselect-all-links", report, want)

	if len(report.TopProducts) != 10 || report.TopProducts[9].SKU != "TIE-TOP-A" {
		t.Fatalf("TopProducts[9] = %+v, want TIE-TOP-A from 3-way tie", report.TopProducts)
	}
	if len(report.ZeroQuoteProducts) != 10 || report.ZeroQuoteProducts[9].SKU != "TIE-ZERO-A" {
		t.Fatalf("ZeroQuoteProducts[9] = %+v, want TIE-ZERO-A from 3-way tie", report.ZeroQuoteProducts)
	}

	foundActivityQuery := false
	for _, q := range qs {
		lower := strings.ToLower(q)
		if strings.Contains(lower, `from "products"`) && strings.Contains(lower, "stock_status") {
			foundActivityQuery = true
			// Expect 24 candidate IDs + 1 workspace_id = 25 placeholders (instead of 35 + 1 = 36).
			placeholders := strings.Count(q, "?")
			if placeholders != 25 {
				t.Errorf("productActivity queried %d params (1 workspace_id + %d ids), want 25 (1 + 24 candidates)\nsql: %s",
					placeholders, placeholders-1, q)
			}
		}
	}
	if !foundActivityQuery {
		t.Fatalf("expected productActivity query on products, got:\n%s", strings.Join(qs, "\n"))
	}
}

func TestAllWorkspaceLinksShortCircuitsWhenEmptyAndIgnoresNonAdmins(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	rep := c.Create(factories.WorkspaceMember.Recycle(workspace))
	otherRep := c.Create(factories.WorkspaceMember.Recycle(workspace))
	list := c.Create(factories.PriceList.Recycle(workspace))

	repLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = rep.ID
		l.CreatedByMember = &rep
		l.Token = "optin-rep"
	})
	otherLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = otherRep.ID
		l.CreatedByMember = &otherRep
		l.Token = "optin-other"
	})

	now := time.Now().UTC()
	for _, l := range []models.CatalogLink{repLink, otherLink} {
		ev := models.CatalogEvent{
			WorkspaceID: workspace.ID, CatalogLinkID: l.ID,
			EventType: models.EventLinkOpen, SessionHash: "s-" + l.Token, OccurredAt: now.Add(-time.Hour),
		}
		ev.Metadata.V = map[string]string{}
		if err := model.Create(ctx, &ev); err != nil {
			t.Fatal(err)
		}
	}

	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		t.Fatal(err)
	}

	// Empty link slice with AllWorkspaceLinks() must still short-circuit with zero rollup/event queries.
	start()
	dash, err := intent.NewMetrics(admin, nil).AllWorkspaceLinks().Dashboard(ctx, now, models.ARS)
	dashQueries := stop()
	if err != nil {
		t.Fatal(err)
	}
	if dash.KPIs.Quotes.Current != 0 || len(dashQueries) != 0 {
		t.Errorf("empty admin Dashboard with AllWorkspaceLinks ran %d queries (want 0): %v", len(dashQueries), dashQueries)
	}

	start()
	report, err := intent.NewMetrics(admin, nil).AllWorkspaceLinks().Analytics(ctx, rng)
	analyticsQueries := stop()
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.Opens != 0 {
		t.Errorf("empty admin Analytics with AllWorkspaceLinks totals = %+v, want zero", report.Totals)
	}
	for _, q := range analyticsQueries {
		lower := strings.ToLower(q)
		if strings.Contains(lower, "daily_") || strings.Contains(lower, "catalog_events") {
			t.Errorf("empty admin Analytics with AllWorkspaceLinks queried %s", q)
		}
	}

	// Non-admin calling AllWorkspaceLinks() must still scope to their own links.
	repReport, err := intent.NewMetrics(rep, []models.CatalogLink{repLink}).AllWorkspaceLinks().Analytics(ctx, rng)
	if err != nil {
		t.Fatal(err)
	}
	if repReport.Totals.Opens != 1 {
		t.Errorf("rep Analytics with AllWorkspaceLinks opens = %d, want 1 (scoped to repLink)", repReport.Totals.Opens)
	}
}
