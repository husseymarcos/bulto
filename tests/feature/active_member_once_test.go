package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
)

// countActiveMemberSelects counts the ActiveMember-shaped lookup:
// workspace_members filtered by workspace, user and active, limited to one.
func countActiveMemberSelects(queries []string) int {
	n := 0
	for _, q := range queries {
		lower := strings.ToLower(q)
		if strings.Contains(lower, `from "workspace_members"`) &&
			strings.Contains(lower, `"workspace_id" = ?`) &&
			strings.Contains(lower, `"user_id" = ?`) &&
			strings.Contains(lower, `"active" = ?`) &&
			strings.Contains(lower, "limit 1") {
			n++
		}
	}
	return n
}

// countJoinSelects counts JOIN selects from one table to another, quoted
// or not: `from "workspace_members" ... inner join "workspaces"` for the
// framework builder, bare identifiers for raw SQL.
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

// Rank 23: the route-workspace membership is resolved once per admin
// request (in middleware, after the session) and shared by the handler's
// admin.Resolve and the Inertia share props.
func TestActiveMemberResolvedOncePerAdminRequest(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)

	ws1 := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(ws1).State(factories.Admin))
	ws2 := client.Create(factories.Workspace)
	// Same user, second workspace, as a rep: the stash must not leak
	// ws1's admin membership into ws2's request.
	client.Create(factories.WorkspaceMember.Recycle(ws2).Recycle(adminMember.User))
	nonMember := client.Create(factories.User)

	authed := client.ActingAs(adminMember.User).WithoutRedirects()

	measure := func(label string, wantAM int, fn func()) []string {
		t.Helper()
		startCapture()
		fn()
		qs := stopCapture()
		t.Logf("%s: total=%d workspace_members=%d active_member=%d",
			label, len(qs), countTableSelects(qs, "workspace_members"), countActiveMemberSelects(qs))
		if got := countActiveMemberSelects(qs); got != wantAM {
			t.Errorf("%s ran %d ActiveMember selects, want %d\nqueries:\n%s",
				label, got, wantAM, strings.Join(qs, "\n"))
		}
		return qs
	}

	// Admin in the route workspace: one ActiveMember for handler + share,
	// plus many_workspaces' EXISTS as the only other workspace_members query.
	measure("GET ws1/products (admin)", 1, func() {
		authed.Get(fmt.Sprintf("/admin/%d/products", ws1.ID)).
			AssertOK().
			AssertInertia("Admin/Products").
			AssertProp("member_role", string(models.RoleAdmin)).
			AssertProp("many_workspaces", true)
	})

	// Same user in ws2 as a rep: ResolveAdmin still refuses, with the
	// rep role from ws2's own membership, still exactly one lookup.
	measure("GET ws2/products (rep there, admin in ws1)", 1, func() {
		authed.Get(fmt.Sprintf("/admin/%d/products", ws2.ID)).
			AssertForbidden().
			AssertInertia("Error").
			AssertProp("member_role", string(models.RoleRep))
	})

	// Signed-in non-member: not-found is stashed, so share reuses it
	// instead of querying a second time; the 404 deny is unchanged.
	measure("GET ws1/products (non-member)", 1, func() {
		client.ActingAs(&nonMember).WithoutRedirects().
			Get(fmt.Sprintf("/admin/%d/products", ws1.ID)).
			AssertNotFound().
			AssertInertia("Error").
			AssertProp("many_workspaces", false)
	})

	// Guest: no query at all, and the same redirect to login as before.
	measure("GET ws1/products (guest)", 0, func() {
		client.WithoutRedirects().
			Get(fmt.Sprintf("/admin/%d/products", ws1.ID)).
			AssertRedirect("/login")
	})

	// Public catalog (signed out, warmed cache): no workspace route
	// parameter, so the middleware never queries.
	list := client.Create(factories.PriceList.Recycle(ws1))
	link := client.Create(
		factories.CatalogLink.For("created_by_member", adminMember).For("price_list", list),
		func(l *models.CatalogLink) { l.Token = "active-member-once-link" },
	)
	guest := client.NewBrowser()
	guest.Get("/c/" + link.Token).AssertOK() // warm the page cache
	measure("GET /c/{token} (public catalog, cache hit)", 0, func() {
		guest.Get("/c/" + link.Token).AssertOK()
	})
}

// The stash lives in one request's context: deactivating the membership
// takes effect on the very next request, which re-resolves (once) and
// stashes the not-found.
func TestActiveMemberStashIsPerRequest(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	authed := client.ActingAs(member.User).WithoutRedirects()
	url := fmt.Sprintf("/admin/%d/products", workspace.ID)

	startCapture()
	authed.Get(url).AssertOK().AssertInertia("Admin/Products")
	qs := stopCapture()
	if got := countActiveMemberSelects(qs); got != 1 {
		t.Fatalf("first visit ran %d ActiveMember selects, want 1\nqueries:\n%s",
			got, strings.Join(qs, "\n"))
	}

	if err := model.Update(client.Context(), &member, db.Values{"active": false}); err != nil {
		t.Fatal(err)
	}

	startCapture()
	authed.Get(url).
		AssertNotFound().
		AssertInertia("Error").
		AssertProp("many_workspaces", false)
	qs = stopCapture()
	if got := countActiveMemberSelects(qs); got != 1 {
		t.Errorf("visit after deactivation ran %d ActiveMember selects, want 1 (re-resolved, not-found stashed)\nqueries:\n%s",
			got, strings.Join(qs, "\n"))
	}
}

// The setup wizard has no workspace route parameter, so middleware
// installs no stash. Onboarding Resolve still resolves workspace and
// membership in exactly one trip: the FirstPendingOnboarding JOIN, whose
// membership seeds the stash admin.For reads instead of querying again.
func TestSetupWizardResolvesOnboardingInOneJoin(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	startCapture()
	client.ActingAs(admin.User).WithoutRedirects().
		Get("/bienvenida/empresa").
		AssertOK().
		AssertInertia("Onboarding/Company").
		AssertProp("workspace.name", workspace.Name)
	qs := stopCapture()
	if got := countActiveMemberSelects(qs); got != 0 {
		t.Errorf("wizard visit ran %d ActiveMember selects, want 0 (JOIN replaces the For fallback query)\nqueries:\n%s",
			got, strings.Join(qs, "\n"))
	}
	if got := countJoinSelects(qs, "workspace_members", "workspaces"); got != 1 {
		t.Errorf("wizard visit ran %d workspace_members-workspaces JOIN selects, want 1\nqueries:\n%s",
			got, strings.Join(qs, "\n"))
	}
}
