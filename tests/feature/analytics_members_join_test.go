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

func TestAdminAnalyticsLoadsMembersWithSingleLeftJoin(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	activeUser := c.Create(factories.User, func(u *models.User) { u.Name = "Lucia Activa" })
	activeRep := c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(activeUser))
	inactiveUser := c.Create(factories.User, func(u *models.User) { u.Name = "Mateo Inactivo" })
	inactiveRep := c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(inactiveUser).State(factories.Inactive))
	list := c.Create(factories.PriceList.Recycle(workspace))

	activeLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = activeRep.ID
		l.CreatedByMember = &activeRep
		l.Token = "analytics-join-active"
		l.Title = "Catalogo Activo"
	})
	inactiveLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = inactiveRep.ID
		l.CreatedByMember = &inactiveRep
		l.Token = "analytics-join-inactive"
		l.Title = "Catalogo Historico"
	})

	now := time.Now().UTC()
	seedOpen := func(link models.CatalogLink, session string, offset time.Duration) {
		ev := models.CatalogEvent{
			WorkspaceID: workspace.ID, CatalogLinkID: link.ID,
			EventType: models.EventLinkOpen, SessionHash: session, OccurredAt: now.Add(-offset),
		}
		ev.Metadata.V = map[string]string{}
		if err := model.Create(ctx, &ev); err != nil {
			t.Fatal(err)
		}
	}
	seedQuote := func(link models.CatalogLink, rep models.WorkspaceMember, offset time.Duration) {
		c.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = rep.ID
			q.Status = models.QuoteNew
			q.TotalCents = 15_000
			q.CreatedAt = now.Add(-offset)
		})
	}

	// Active rep: 2 opens, 1 quote. Inactive rep: 1 open, 2 quotes.
	seedOpen(activeLink, "s-active-1", time.Hour)
	seedOpen(activeLink, "s-active-2", 2*time.Hour)
	seedQuote(activeLink, activeRep, time.Hour)
	seedOpen(inactiveLink, "s-inactive-1", time.Hour)
	seedQuote(inactiveLink, inactiveRep, time.Hour)
	seedQuote(inactiveLink, inactiveRep, 2*time.Hour)

	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		t.Fatal(err)
	}

	links := []models.CatalogLink{activeLink, inactiveLink}
	start()
	report, err := intent.NewMetrics(admin, links).AllWorkspaceLinks().Analytics(ctx, rng)
	qs := stop()
	if err != nil {
		t.Fatal(err)
	}

	// Both active and inactive rep names must resolve in ByRep and ByLink.
	if len(report.ByRep) != 2 {
		t.Fatalf("ByRep = %+v, want 2 reps (active and inactive)", report.ByRep)
	}
	if report.ByRep[0] != (intent.RepStat{MemberID: activeRep.ID, Name: "Lucia Activa", Opens: 2, Quotes: 1}) {
		t.Errorf("ByRep[0] = %+v, want active rep Lucia Activa (2 opens, 1 quote)", report.ByRep[0])
	}
	if report.ByRep[1] != (intent.RepStat{MemberID: inactiveRep.ID, Name: "Mateo Inactivo", Opens: 1, Quotes: 2}) {
		t.Errorf("ByRep[1] = %+v, want inactive rep Mateo Inactivo (1 open, 2 quotes)", report.ByRep[1])
	}
	if len(report.ByLink) != 2 || report.ByLink[0].RepName != "Lucia Activa" || report.ByLink[1].RepName != "Mateo Inactivo" {
		t.Errorf("ByLink = %+v, want RepName resolved for both active and inactive reps", report.ByLink)
	}

	var memberQueries []string
	userEagerQueries := 0
	for _, q := range qs {
		lower := strings.ToLower(q)
		if strings.Contains(lower, `from "workspace_members"`) {
			memberQueries = append(memberQueries, q)
		}
		if strings.Contains(lower, `from "users"`) {
			userEagerQueries++
		}
	}

	t.Logf("Admin Analytics total queries: %d, workspace_members queries: %d, users eager-load queries: %d",
		len(qs), len(memberQueries), userEagerQueries)
	if len(memberQueries) != 1 {
		t.Fatalf("workspace_members queries = %d, want 1\nqueries:\n%s", len(memberQueries), strings.Join(qs, "\n"))
	}
	lowerMember := strings.ToLower(memberQueries[0])
	if !strings.Contains(lowerMember, "left join") || !strings.Contains(lowerMember, "users") {
		t.Errorf("workspace_members query does not LEFT JOIN users: %s", memberQueries[0])
	}
	if strings.Contains(lowerMember, `"workspace_members".*`) {
		t.Errorf("workspace_members query selects all columns instead of narrow projection: %s", memberQueries[0])
	}
	if strings.Contains(lowerMember, "active") {
		t.Errorf("workspace_members query must not filter by active: %s", memberQueries[0])
	}
	if userEagerQueries != 0 {
		t.Errorf("users eager-load queries = %d, want 0\nqueries:\n%s", userEagerQueries, strings.Join(qs, "\n"))
	}

	// End-to-end HTTP check: Admin Analytics page resolves both active and inactive reps.
	c.ActingAs(admin.User).Get(fmt.Sprintf("/admin/%d/analytics", workspace.ID)).
		AssertOK().
		AssertInertia("Admin/Analytics").
		AssertProp("by_rep.0.name", "Lucia Activa").
		AssertProp("by_rep.1.name", "Mateo Inactivo")
}

func BenchmarkAdminAnalyticsMembers(b *testing.B) {
	c, _, _ := newClientWithQueryLog(b)
	ctx := c.Context()

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := c.Create(factories.PriceList.Recycle(workspace))

	now := time.Now().UTC()
	links := make([]models.CatalogLink, 25)
	for i := range links {
		u := c.Create(factories.User, func(u *models.User) { u.Name = fmt.Sprintf("Rep %02d", i) })
		var rep models.WorkspaceMember
		if i%5 == 0 {
			rep = c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(u).State(factories.Inactive))
		} else {
			rep = c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(u))
		}
		link := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
			l.CreatedByMemberID = rep.ID
			l.CreatedByMember = &rep
			l.Token = fmt.Sprintf("bench-analytics-member-%02d", i)
			l.Title = fmt.Sprintf("Catalog %02d", i)
		})
		links[i] = link
		ev := models.CatalogEvent{
			WorkspaceID: workspace.ID, CatalogLinkID: link.ID,
			EventType: models.EventLinkOpen, SessionHash: fmt.Sprintf("s-%02d", i), OccurredAt: now.Add(-time.Hour),
		}
		ev.Metadata.V = map[string]string{}
		if err := model.Create(ctx, &ev); err != nil {
			b.Fatal(err)
		}
		c.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = rep.ID
			q.Status = models.QuoteNew
			q.TotalCents = 10_000
			q.CreatedAt = now.Add(-time.Hour)
		})
	}

	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		b.Fatal(err)
	}
	metrics := intent.NewMetrics(admin, links).AllWorkspaceLinks()
	if _, err := metrics.Analytics(ctx, rng); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := metrics.Analytics(ctx, rng); err != nil {
			b.Fatal(err)
		}
	}
}
