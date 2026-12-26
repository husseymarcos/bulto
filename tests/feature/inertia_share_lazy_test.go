package feature_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestInertiaShareQueriesAreLazy(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	otherWorkspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client.Create(factories.WorkspaceMember.Recycle(otherWorkspace).Recycle(adminMember.User).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := client.Create(factories.CatalogLink.For("created_by_member", adminMember).For("price_list", list))
	client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.Status = models.QuoteNew
	})

	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product))

	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	// 1. Workspace PUT returning 302/303 redirect: 0 share() DB queries.
	pricesURL := fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)
	startCapture()
	authed.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "850"}).AssertRedirectBack()
	putQueries := stopCapture()
	t.Logf("PUT redirect: total=%d workspace_members=%d quotes=%d",
		len(putQueries), countTableSelects(putQueries, "workspace_members"), countTableSelects(putQueries, "quote_requests"))
	if got := countTableSelects(putQueries, "workspace_members"); got != 2 {
		t.Errorf("PUT redirect queried workspace_members %d times, want 2 (middleware ActiveMember + Write re-check only)\nqueries:\n%s",
			got, strings.Join(putQueries, "\n"))
	}
	if got := countTableSelects(putQueries, "quote_requests"); got != 0 {
		t.Errorf("PUT redirect queried quotes %d times, want 0\nqueries:\n%s",
			got, strings.Join(putQueries, "\n"))
	}

	// 2. Workspace POST returning 204 No Content (photo upload): 0 share() DB queries.
	content, err := os.ReadFile(writeTestPNGUpload(t).path)
	if err != nil {
		t.Fatal(err)
	}
	photo := webtest.File{Field: "image", Name: "foto.png", Content: content}
	startCapture()
	authed.Upload(fmt.Sprintf("%s/photos/%d", base, product.ID), nil, photo).AssertNoContent()
	photoQueries := stopCapture()
	t.Logf("POST 204 photo: total=%d workspace_members=%d quotes=%d",
		len(photoQueries), countTableSelects(photoQueries, "workspace_members"), countTableSelects(photoQueries, "quote_requests"))
	if got := countTableSelects(photoQueries, "workspace_members"); got != 2 {
		t.Errorf("POST 204 photo queried workspace_members %d times, want 2 (middleware ActiveMember + Write re-check only)\nqueries:\n%s",
			got, strings.Join(photoQueries, "\n"))
	}
	if got := countTableSelects(photoQueries, "quote_requests"); got != 0 {
		t.Errorf("POST 204 photo queried quotes %d times, want 0\nqueries:\n%s",
			got, strings.Join(photoQueries, "\n"))
	}

	// 3. Full Inertia render: the middleware resolves ActiveMember once for
	// the request and both ResolveAdmin and share() read that stash, so the
	// only other workspace_members query is many_workspaces' EXISTS.
	importsURL := base + "/imports"
	startCapture()
	fullResp := authed.Get(importsURL).AssertInertia("Admin/Import")
	fullQueries := stopCapture()
	t.Logf("Full GET /imports: total=%d workspace_members=%d quotes=%d",
		len(fullQueries), countTableSelects(fullQueries, "workspace_members"), countTableSelects(fullQueries, "quote_requests"))
	fullResp.
		AssertProp("member_role", string(models.RoleAdmin)).
		AssertProp("many_workspaces", true).
		AssertProp("new_quotes", 1).
		AssertProp("auth.user.id", adminMember.User.ID)
	if got := countTableSelects(fullQueries, "workspace_members"); got != 2 {
		t.Errorf("full render queried workspace_members %d times, want 2 (middleware-stashed ActiveMember + many_workspaces EXISTS)\nqueries:\n%s",
			got, strings.Join(fullQueries, "\n"))
	}
	if got := countTableSelects(fullQueries, "quote_requests"); got != 1 {
		t.Errorf("full render queried quotes %d times, want 1\nqueries:\n%s",
			got, strings.Join(fullQueries, "\n"))
	}

	// Extract Inertia version for partial reload requests.
	type inertiaPage struct {
		Version string                     `json:"version"`
		Props   map[string]json.RawMessage `json:"props"`
	}
	_, rest, ok := strings.Cut(fullResp.Body, `type="application/json">`)
	if !ok {
		t.Fatalf("could not find inertia page payload in HTML")
	}
	encoded, _, _ := strings.Cut(rest, "</script>")
	var page inertiaPage
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		t.Fatalf("unmarshal inertia page: %v", err)
	}

	// 4. Partial reload requesting only "imports": 0 share() DB queries.
	inertiaVisit := authed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		WithHeader("X-Inertia-Partial-Component", "Admin/Import")
	startCapture()
	partialBody := inertiaVisit.
		WithHeader("X-Inertia-Partial-Data", "imports").
		Get(importsURL).AssertOK().Body
	partialQueries := stopCapture()
	t.Logf("Partial reload (imports): total=%d workspace_members=%d quotes=%d",
		len(partialQueries), countTableSelects(partialQueries, "workspace_members"), countTableSelects(partialQueries, "quote_requests"))
	var partialPage inertiaPage
	if err := json.Unmarshal([]byte(partialBody), &partialPage); err != nil {
		t.Fatalf("unmarshal partial page: %v", err)
	}
	if _, ok := partialPage.Props["imports"]; !ok {
		t.Fatalf("partial reload missing imports prop: %v", partialPage.Props)
	}
	for _, omitted := range []string{"member_role", "many_workspaces", "new_quotes"} {
		if _, present := partialPage.Props[omitted]; present {
			t.Errorf("partial reload unexpectedly included %q", omitted)
		}
	}
	if got := countTableSelects(partialQueries, "workspace_members"); got != 1 {
		t.Errorf("partial reload (imports) queried workspace_members %d times, want 1 (middleware ActiveMember only; ResolveAdmin reads the stash)\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}
	if got := countTableSelects(partialQueries, "quote_requests"); got != 0 {
		t.Errorf("partial reload (imports) queried quotes %d times, want 0\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}

	// 5. Partial reload requesting only "member_role": served from the
	// middleware stash, quoteinbox.Unanswered and belongsToManyWorkspaces
	// do NOT run.
	startCapture()
	roleBody := inertiaVisit.
		WithHeader("X-Inertia-Partial-Data", "member_role").
		Get(importsURL).AssertOK().Body
	roleQueries := stopCapture()
	t.Logf("Partial reload (member_role): total=%d workspace_members=%d quotes=%d",
		len(roleQueries), countTableSelects(roleQueries, "workspace_members"), countTableSelects(roleQueries, "quote_requests"))
	var rolePage inertiaPage
	if err := json.Unmarshal([]byte(roleBody), &rolePage); err != nil {
		t.Fatalf("unmarshal member_role partial page: %v", err)
	}
	if string(rolePage.Props["member_role"]) != `"admin"` {
		t.Errorf("member_role = %s, want \"admin\"", rolePage.Props["member_role"])
	}
	if got := countTableSelects(roleQueries, "workspace_members"); got != 1 {
		t.Errorf("partial reload (member_role) queried workspace_members %d times, want 1 (middleware-stashed ActiveMember)\nqueries:\n%s",
			got, strings.Join(roleQueries, "\n"))
	}
	if got := countTableSelects(roleQueries, "quote_requests"); got != 0 {
		t.Errorf("partial reload (member_role) queried quotes %d times, want 0\nqueries:\n%s",
			got, strings.Join(roleQueries, "\n"))
	}
}

func BenchmarkInertiaSharePartialReload(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	importsURL := fmt.Sprintf("/admin/%d/imports", workspace.ID)

	fullBody := authed.Get(importsURL).AssertOK().Body
	_, rest, ok := strings.Cut(fullBody, `type="application/json">`)
	if !ok {
		b.Fatal("could not find inertia page payload")
	}
	encoded, _, _ := strings.Cut(rest, "</script>")
	var page struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		b.Fatal(err)
	}

	visit := authed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		WithHeader("X-Inertia-Partial-Component", "Admin/Import").
		WithHeader("X-Inertia-Partial-Data", "imports")

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		visit.Get(importsURL).AssertOK()
	}
}

func BenchmarkInertiaShareRedirectMutation(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(adminMember.User).WithoutRedirects()

	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))
	tier := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(product))

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)
	priceURL := fmt.Sprintf("%s/%d", pricesURL, tier.ID)
	authed.From(pricesURL).PutJSON(priceURL, map[string]any{"unit_price": "100"}).AssertRedirectBack()

	payloads := []map[string]any{
		{"unit_price": "250,50"},
		{"unit_price": "300,00"},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		authed.From(pricesURL).PutJSON(priceURL, payloads[i%len(payloads)]).AssertRedirectBack()
	}
}
