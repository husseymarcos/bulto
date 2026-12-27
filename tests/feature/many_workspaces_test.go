package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestManyWorkspacesQueries(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)

	// 0-workspace user: /admin renders Admin/Workspaces with many_workspaces=false
	// and no extra workspace_members query from bootstrap.share.
	zeroUser := client.Create(factories.User)
	startCapture()
	zeroResp := client.ActingAs(&zeroUser).WithoutRedirects().Get("/admin").
		AssertOK().
		AssertInertia("Admin/Workspaces")
	zeroQueries := stopCapture()
	t.Logf("0-workspace GET /admin: total=%d workspace_members=%d\n%s",
		len(zeroQueries), countTableSelects(zeroQueries, "workspace_members"), strings.Join(zeroQueries, "\n"))
	zeroResp.AssertProp("many_workspaces", false)
	if got := countTableSelects(zeroQueries, "workspace_members"); got != 1 {
		t.Errorf("0-workspace GET /admin queried workspace_members %d times, want 1 (admin.Index only)\nqueries:\n%s",
			got, strings.Join(zeroQueries, "\n"))
	}

	// 1-workspace user (plus one inactive membership to ensure active=true filter holds).
	ws1 := client.Create(factories.Workspace)
	singleAdmin := client.Create(factories.WorkspaceMember.Recycle(ws1).State(factories.Admin))
	inactiveWS := client.Create(factories.Workspace)
	client.Create(factories.WorkspaceMember.Recycle(inactiveWS).Recycle(singleAdmin.User), func(m *models.WorkspaceMember) {
		m.Active = false
	})

	// /admin for 1-workspace user redirects to /admin/{workspace}; following redirects
	// renders the dashboard with many_workspaces=false and 0 extra queries on /admin.
	startCapture()
	singleAdminRedirect := client.ActingAs(singleAdmin.User).WithoutRedirects().Get("/admin")
	singleRedirectQueries := stopCapture()
	t.Logf("1-workspace GET /admin (no redirect): total=%d workspace_members=%d",
		len(singleRedirectQueries), countTableSelects(singleRedirectQueries, "workspace_members"))
	singleAdminRedirect.AssertRedirect(fmt.Sprintf("/admin/%d", ws1.ID))
	if got := countTableSelects(singleRedirectQueries, "workspace_members"); got != 1 {
		t.Errorf("1-workspace GET /admin redirect queried workspace_members %d times, want 1\nqueries:\n%s",
			got, strings.Join(singleRedirectQueries, "\n"))
	}

	// /admin/{workspace}/imports for 1-workspace user: many_workspaces=false via EXISTS (no COUNT(*)).
	singleURL := fmt.Sprintf("/admin/%d/imports", ws1.ID)
	startCapture()
	singleWSResp := client.ActingAs(singleAdmin.User).WithoutRedirects().Get(singleURL).
		AssertOK().
		AssertInertia("Admin/Import")
	singleWSQueries := stopCapture()
	t.Logf("1-workspace GET %s: total=%d workspace_members=%d\n%s",
		singleURL, len(singleWSQueries), countTableSelects(singleWSQueries, "workspace_members"), strings.Join(singleWSQueries, "\n"))
	singleWSResp.AssertProp("many_workspaces", false)
	assertWorkspaceMembersUsesExistsNotCount(t, "1-workspace "+singleURL, singleWSQueries)

	// /admin/999 (non-member 404) for 1-workspace user: must return many_workspaces=false
	// (no false positive from workspace_id != 999) and no COUNT/EXISTS query.
	startCapture()
	notFoundResp := client.ActingAs(singleAdmin.User).WithoutRedirects().Get("/admin/999").
		AssertNotFound().
		AssertInertia("Error")
	notFoundQueries := stopCapture()
	t.Logf("1-workspace GET /admin/999: total=%d workspace_members=%d\n%s",
		len(notFoundQueries), countTableSelects(notFoundQueries, "workspace_members"), strings.Join(notFoundQueries, "\n"))
	notFoundResp.AssertProp("many_workspaces", false)
	if got := countTableSelects(notFoundQueries, "workspace_members"); got != 1 {
		t.Errorf("1-workspace GET /admin/999 queried workspace_members %d times, want 1 (middleware-stashed ActiveMember; share reuses the not-found)\nqueries:\n%s",
			got, strings.Join(notFoundQueries, "\n"))
	}

	// Multi-workspace user: add a second active workspace.
	ws2 := client.Create(factories.Workspace)
	client.Create(factories.WorkspaceMember.Recycle(ws2).Recycle(singleAdmin.User).State(factories.Admin))

	// /admin for multi-workspace user: renders Admin/Workspaces with many_workspaces=true
	// and only 1 workspace_members query (admin.Index reuses len(companies) > 1).
	startCapture()
	multiAdminResp := client.ActingAs(singleAdmin.User).WithoutRedirects().Get("/admin").
		AssertOK().
		AssertInertia("Admin/Workspaces")
	multiAdminQueries := stopCapture()
	t.Logf("multi-workspace GET /admin: total=%d workspace_members=%d\n%s",
		len(multiAdminQueries), countTableSelects(multiAdminQueries, "workspace_members"), strings.Join(multiAdminQueries, "\n"))
	multiAdminResp.AssertProp("many_workspaces", true)
	if got := countTableSelects(multiAdminQueries, "workspace_members"); got != 1 {
		t.Errorf("multi-workspace GET /admin queried workspace_members %d times, want 1 (admin.Index only, 0 extra for many_workspaces)\nqueries:\n%s",
			got, strings.Join(multiAdminQueries, "\n"))
	}

	// /admin/{workspace}/imports for multi-workspace user: many_workspaces=true via EXISTS (no COUNT(*)).
	startCapture()
	multiWSResp := client.ActingAs(singleAdmin.User).WithoutRedirects().Get(singleURL).
		AssertOK().
		AssertInertia("Admin/Import")
	multiWSQueries := stopCapture()
	t.Logf("multi-workspace GET %s: total=%d workspace_members=%d\n%s",
		singleURL, len(multiWSQueries), countTableSelects(multiWSQueries, "workspace_members"), strings.Join(multiWSQueries, "\n"))
	multiWSResp.AssertProp("many_workspaces", true)
	assertWorkspaceMembersUsesExistsNotCount(t, "multi-workspace "+singleURL, multiWSQueries)
}

func assertWorkspaceMembersUsesExistsNotCount(t *testing.T, label string, queries []string) {
	t.Helper()
	var sawExists, sawCount bool
	for _, q := range queries {
		lower := strings.ToLower(q)
		if !strings.Contains(lower, "workspace_members") {
			continue
		}
		// The combined badge query counts quote_requests in the same statement
		// as the membership EXISTS; only a COUNT over workspace_members is banned.
		if idx := strings.Index(lower, "count("); idx >= 0 {
			rest := lower[idx:]
			wm := strings.Index(rest, "workspace_members")
			qr := strings.Index(rest, "quote_requests")
			if wm >= 0 && (qr < 0 || wm < qr) {
				sawCount = true
			}
		}
		if strings.Contains(lower, "exists(") || strings.Contains(lower, "limit 1") {
			if strings.Contains(lower, "!=") || strings.Contains(lower, "<>") {
				sawExists = true
			}
		}
	}
	if sawCount {
		t.Errorf("%s: used COUNT(*) on workspace_members instead of EXISTS\nqueries:\n%s",
			label, strings.Join(queries, "\n"))
	}
	if !sawExists {
		t.Errorf("%s: expected EXISTS / LIMIT 1 with workspace_id != ? on workspace_members\nqueries:\n%s",
			label, strings.Join(queries, "\n"))
	}
}

func BenchmarkAdminIndexManyWorkspaces(b *testing.B) {
	client := tests.New(b)
	user := client.Create(factories.User)
	for range 20 {
		ws := client.Create(factories.Workspace)
		client.Create(factories.WorkspaceMember.Recycle(ws).Recycle(user).State(factories.Admin))
	}
	authed := client.ActingAs(&user).WithoutRedirects()
	authed.Get("/admin").AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		authed.Get("/admin").AssertOK()
	}
}

func BenchmarkWorkspaceManyWorkspacesExists(b *testing.B) {
	client := tests.New(b)
	user := client.Create(factories.User)
	var firstWS models.Workspace
	for i := range 20 {
		ws := client.Create(factories.Workspace)
		if i == 0 {
			firstWS = ws
		}
		client.Create(factories.WorkspaceMember.Recycle(ws).Recycle(user).State(factories.Admin))
	}
	authed := client.ActingAs(&user).WithoutRedirects()
	url := fmt.Sprintf("/admin/%d/imports", firstWS.ID)
	authed.Get(url).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		authed.Get(url).AssertOK()
	}
}
