package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestAdminResolveSingleJoinAndShareCache(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)

	workspace := client.Create(factories.Workspace)
	otherWorkspace := client.Create(factories.Workspace)
	inactiveWorkspace := client.Create(factories.Workspace)

	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client.Create(factories.WorkspaceMember.Recycle(inactiveWorkspace).Recycle(adminMember.User).State(factories.Admin), func(m *models.WorkspaceMember) {
		m.Active = false
	})

	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	importsURL := fmt.Sprintf("/admin/%d/imports", workspace.ID)

	// 1. Authorized full Inertia render: workspace + membership resolution +
	// bootstrap.share ActiveMember collapse from 3 queries into 1 INNER JOIN.
	startCapture()
	resp := authed.Get(importsURL).AssertOK().AssertInertia("Admin/Import")
	queries := stopCapture()
	t.Logf("GET %s: total=%d workspaces=%d workspace_members=%d\n%s",
		importsURL, len(queries), countTableSelects(queries, "workspaces"), countTableSelects(queries, "workspace_members"), strings.Join(queries, "\n"))
	resp.AssertProp("member_role", string(models.RoleAdmin)).AssertProp("many_workspaces", false)

	if got := countTableSelects(queries, "workspaces"); got != 0 {
		t.Errorf("GET %s ran %d standalone workspaces queries, want 0 (collapsed into INNER JOIN)\nqueries:\n%s",
			importsURL, got, strings.Join(queries, "\n"))
	}
	if got := countTableSelects(queries, "workspace_members"); got != 2 {
		t.Errorf("GET %s ran %d workspace_members queries, want 2 (1 INNER JOIN in Resolve + 1 EXISTS in many_workspaces; 0 duplicate ActiveMember in share)\nqueries:\n%s",
			importsURL, got, strings.Join(queries, "\n"))
	}
	if got := countJoinSelects(queries, "workspace_members", "workspaces"); got != 1 {
		t.Errorf("GET %s ran %d workspace_members INNER JOIN workspaces queries, want 1\nqueries:\n%s",
			importsURL, got, strings.Join(queries, "\n"))
	}

	// 2. Non-existent workspace, foreign workspace, and inactive membership all
	// answer 404 (anti-probing) with 1 INNER JOIN and 0 extra workspace_members
	// queries during Error page rendering (negative cache hit).
	for _, tc := range []struct {
		name string
		url  string
	}{
		{"missing workspace", "/admin/999"},
		{"non-member workspace", fmt.Sprintf("/admin/%d/imports", otherWorkspace.ID)},
		{"inactive membership", fmt.Sprintf("/admin/%d/imports", inactiveWorkspace.ID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startCapture()
			errResp := authed.Get(tc.url).AssertNotFound().AssertInertia("Error")
			qs := stopCapture()
			t.Logf("GET %s (%s): total=%d workspaces=%d workspace_members=%d\n%s",
				tc.url, tc.name, len(qs), countTableSelects(qs, "workspaces"), countTableSelects(qs, "workspace_members"), strings.Join(qs, "\n"))
			errResp.AssertProp("member_role", nil).AssertProp("many_workspaces", false)

			if got := countTableSelects(qs, "workspaces"); got != 0 {
				t.Errorf("%s ran %d standalone workspaces queries, want 0\nqueries:\n%s", tc.name, got, strings.Join(qs, "\n"))
			}
			if got := countTableSelects(qs, "workspace_members"); got != 1 {
				t.Errorf("%s ran %d workspace_members queries, want 1 (Resolve JOIN only; Error render must hit negative cache)\nqueries:\n%s", tc.name, got, strings.Join(qs, "\n"))
			}
			if got := countJoinSelects(qs, "workspace_members", "workspaces"); got != 1 {
				t.Errorf("%s ran %d workspace_members INNER JOIN workspaces queries, want 1\nqueries:\n%s", tc.name, got, strings.Join(qs, "\n"))
			}
		})
	}

	// 3. Invalid workspace path param answers 404 with 0 DB queries.
	startCapture()
	authed.Get("/admin/not-a-number/imports").AssertNotFound().AssertInertia("Error")
	invalidQueries := stopCapture()
	if got := countTableSelects(invalidQueries, "workspaces") + countTableSelects(invalidQueries, "workspace_members"); got != 0 {
		t.Errorf("invalid workspace param ran %d workspace/member queries, want 0\nqueries:\n%s", got, strings.Join(invalidQueries, "\n"))
	}
}

func TestOnboardingResolveSingleJoinAndTieBreaking(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	// 1. Already onboarded admin workspace (lowest membership ID) -> must be skipped.
	wsDone := client.Create(factories.Workspace)
	client.Create(factories.WorkspaceMember.Recycle(wsDone).Recycle(&user).State(factories.Admin))

	// 2. Pending workspace where user is a rep -> must be skipped.
	wsRep := client.Create(factories.Workspace.State(factories.Onboarding))
	client.Create(factories.WorkspaceMember.Recycle(wsRep).Recycle(&user))

	// 3. Pending workspace where user's admin membership is inactive -> must be skipped.
	wsInactive := client.Create(factories.Workspace.State(factories.Onboarding))
	client.Create(factories.WorkspaceMember.Recycle(wsInactive).Recycle(&user).State(factories.Admin), func(m *models.WorkspaceMember) {
		m.Active = false
	})

	// 4. First pending admin workspace (lower workspace_members.id) -> must win tie-break.
	wsFirst := client.Create(factories.Workspace.State(factories.Onboarding), func(w *models.Workspace) {
		w.Name = "Primera Pendiente"
	})
	client.Create(factories.WorkspaceMember.Recycle(wsFirst).Recycle(&user).State(factories.Admin))

	// 5. Second pending admin workspace (higher workspace_members.id) -> selected only after wsFirst finishes.
	wsSecond := client.Create(factories.Workspace.State(factories.Onboarding), func(w *models.Workspace) {
		w.Name = "Segunda Pendiente"
	})
	client.Create(factories.WorkspaceMember.Recycle(wsSecond).Recycle(&user).State(factories.Admin))

	authed := client.ActingAs(&user).WithoutRedirects()

	startCapture()
	firstResp := authed.Get("/bienvenida/empresa").AssertOK().AssertInertia("Onboarding/Company")
	firstQueries := stopCapture()
	t.Logf("GET /bienvenida/empresa (first): total=%d workspaces=%d workspace_members=%d\n%s",
		len(firstQueries), countTableSelects(firstQueries, "workspaces"), countTableSelects(firstQueries, "workspace_members"), strings.Join(firstQueries, "\n"))
	firstResp.AssertProp("workspace.name", "Primera Pendiente")

	if got := countTableSelects(firstQueries, "workspaces"); got != 0 {
		t.Errorf("GET /bienvenida/empresa ran %d standalone workspaces queries, want 0\nqueries:\n%s", got, strings.Join(firstQueries, "\n"))
	}
	if got := countTableSelects(firstQueries, "workspace_members"); got != 1 {
		t.Errorf("GET /bienvenida/empresa ran %d workspace_members queries, want 1 (single INNER JOIN)\nqueries:\n%s", got, strings.Join(firstQueries, "\n"))
	}
	if got := countJoinSelects(firstQueries, "workspace_members", "workspaces"); got != 1 {
		t.Errorf("GET /bienvenida/empresa ran %d workspace_members INNER JOIN workspaces queries, want 1\nqueries:\n%s", got, strings.Join(firstQueries, "\n"))
	}

	// Mark wsFirst onboarded -> wsSecond is now selected in 1 query.
	now := time.Now().UTC()
	if _, err := db.Table("workspaces").WhereEq("id", wsFirst.ID).Update(ctx, db.Values{"onboarded_at": now}); err != nil {
		t.Fatal(err)
	}
	startCapture()
	secondResp := authed.Get("/bienvenida/empresa").AssertOK().AssertInertia("Onboarding/Company")
	secondQueries := stopCapture()
	secondResp.AssertProp("workspace.name", "Segunda Pendiente")
	if got := countJoinSelects(secondQueries, "workspace_members", "workspaces"); got != 1 {
		t.Errorf("second GET /bienvenida/empresa ran %d JOIN queries, want 1\nqueries:\n%s", got, strings.Join(secondQueries, "\n"))
	}

	// Mark wsSecond onboarded -> ErrDone redirects to /admin in 1 query.
	if _, err := db.Table("workspaces").WhereEq("id", wsSecond.ID).Update(ctx, db.Values{"onboarded_at": now}); err != nil {
		t.Fatal(err)
	}
	startCapture()
	authed.Get("/bienvenida/empresa").AssertRedirect("/admin")
	doneQueries := stopCapture()
	if got := countTableSelects(doneQueries, "workspace_members"); got != 1 {
		t.Errorf("finished GET /bienvenida/empresa ran %d workspace_members queries, want 1\nqueries:\n%s", got, strings.Join(doneQueries, "\n"))
	}
}

func countJoinSelects(queries []string, fromTable, joinTable string) int {
	n := 0
	for _, q := range queries {
		lower := strings.ToLower(q)
		if strings.HasPrefix(lower, "select ") &&
			(strings.Contains(lower, "from "+fromTable) || strings.Contains(lower, `from "`+fromTable+`"`)) &&
			(strings.Contains(lower, "inner join "+joinTable) || strings.Contains(lower, `inner join "`+joinTable+`"`)) {
			n++
		}
	}
	return n
}

func BenchmarkAdminResolveFullRender(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	url := fmt.Sprintf("/admin/%d/imports", workspace.ID)
	authed.Get(url).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		authed.Get(url).AssertOK()
	}
}

func BenchmarkAdminResolveNotFound(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	authed.Get("/admin/999").AssertNotFound()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		authed.Get("/admin/999").AssertNotFound()
	}
}

func BenchmarkOnboardingResolve(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	authed.Get("/bienvenida/empresa").AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		authed.Get("/bienvenida/empresa").AssertOK()
	}
}
