package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
)

func TestAdminDashboardLoadsLinksWithSingleLeftJoin(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	repOneUser := c.Create(factories.User, func(u *models.User) { u.Name = "Lucia Rep" })
	repOne := c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(repOneUser))
	repTwoUser := c.Create(factories.User, func(u *models.User) { u.Name = "Mateo Rep" })
	repTwo := c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(repTwoUser))
	list := c.Create(factories.PriceList.Recycle(workspace))

	labeledLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = repOne.ID
		l.CreatedByMember = &repOne
		l.Token = "dash-join-labeled"
		l.Title = "Catalogo Mayorista"
		l.ClientLabel = new("Distribuidora Norte")
	})
	unlabeledLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = repTwo.ID
		l.CreatedByMember = &repTwo
		l.Token = "dash-join-unlabeled"
		l.Title = "Catalogo General"
		l.ClientLabel = nil
	})
	emptyLabelLink := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
		l.CreatedByMemberID = repOne.ID
		l.CreatedByMember = &repOne
		l.Token = "dash-join-empty"
		l.Title = "Catalogo Temporada"
		l.ClientLabel = new("")
	})

	now := time.Now().UTC()
	seedQuote := func(link models.CatalogLink, rep models.WorkspaceMember, cents int64, offset time.Duration) {
		c.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = rep.ID
			q.Status = models.QuoteNew
			q.TotalCents = cents
			q.CreatedAt = now.Add(-offset)
		})
	}
	// repOne: 3 quotes (2 on labeledLink, 1 on emptyLabelLink); repTwo: 2 quotes (unlabeledLink).
	seedQuote(labeledLink, repOne, 15_000, time.Hour)
	seedQuote(labeledLink, repOne, 25_000, 2*time.Hour)
	seedQuote(unlabeledLink, repTwo, 30_000, 3*time.Hour)
	seedQuote(unlabeledLink, repTwo, 20_000, 4*time.Hour)
	seedQuote(emptyLabelLink, repOne, 10_000, 5*time.Hour)

	base := fmt.Sprintf("/admin/%d", workspace.ID)
	adminClient := c.ActingAs(admin.User)

	start()
	page := adminClient.Get(base).AssertOK().AssertInertia("Admin/Dashboard")
	qs := stop()

	page.
		AssertProp("by_rep.0.label", "Lucia Rep").
		AssertProp("by_rep.0.quotes", 3).
		AssertProp("by_rep.1.label", "Mateo Rep").
		AssertProp("by_rep.1.quotes", 2).
		AssertProp("by_link.0.label", "Catalogo General").
		AssertProp("by_link.0.quotes", 2).
		AssertProp("by_link.1.label", "Distribuidora Norte").
		AssertProp("by_link.1.quotes", 2).
		AssertProp("by_link.2.label", "Catalogo Temporada").
		AssertProp("by_link.2.quotes", 1)

	eagerQueries := 0
	var linkQueries []string
	for _, q := range qs {
		lower := strings.ToLower(q)
		if strings.Contains(lower, `from "catalog_links"`) {
			linkQueries = append(linkQueries, q)
		}
		if (strings.Contains(lower, `from "workspace_members"`) || strings.Contains(lower, `from "users"`)) &&
			strings.Contains(lower, `"id" in (`) {
			eagerQueries++
		}
	}

	t.Logf("Admin dashboard total queries: %d, eager-load queries: %d", len(qs), eagerQueries)
	if len(linkQueries) != 1 {
		t.Fatalf("catalog_links selects = %d, want 1\nqueries:\n%s", len(linkQueries), strings.Join(qs, "\n"))
	}
	lowerLink := strings.ToLower(linkQueries[0])
	if !strings.Contains(lowerLink, "left join") || !strings.Contains(lowerLink, "workspace_members") || !strings.Contains(lowerLink, "users") {
		t.Errorf("catalog_links query does not LEFT JOIN workspace_members and users: %s", linkQueries[0])
	}
	if strings.Contains(lowerLink, `"catalog_links".*`) {
		t.Errorf("catalog_links query selects all columns instead of narrow projection: %s", linkQueries[0])
	}
	if eagerQueries != 0 {
		t.Errorf("workspace_members/users eager-load queries = %d, want 0\nqueries:\n%s", eagerQueries, strings.Join(qs, "\n"))
	}
	if len(qs) > 11 {
		t.Errorf("Admin dashboard ran %d queries, want <= 11\nqueries:\n%s", len(qs), strings.Join(qs, "\n"))
	}

	// Rep path must remain untouched and still populate selling shortcuts.
	c.ActingAs(repOne.User).Get(base).AssertOK().AssertInertia("Admin/Dashboard").
		AssertProp("member_role", "rep").
		AssertProp("selling.links.0.token", "dash-join-empty").
		AssertProp("selling.links.1.token", "dash-join-labeled")
}

func BenchmarkAdminDashboard(b *testing.B) {
	c, _, _ := newClientWithQueryLog(b)

	workspace := c.Create(factories.Workspace)
	admin := c.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := c.Create(factories.PriceList.Recycle(workspace))

	reps := make([]models.WorkspaceMember, 10)
	for i := range reps {
		u := c.Create(factories.User, func(u *models.User) { u.Name = fmt.Sprintf("Rep %02d", i) })
		reps[i] = c.Create(factories.WorkspaceMember.Recycle(workspace).Recycle(u))
	}

	now := time.Now().UTC()
	for i := range 50 {
		rep := reps[i%len(reps)]
		link := c.Create(factories.CatalogLink.Recycle(workspace).Recycle(list), func(l *models.CatalogLink) {
			l.CreatedByMemberID = rep.ID
			l.CreatedByMember = &rep
			l.Token = fmt.Sprintf("bench-dash-link-%03d", i)
			l.Title = fmt.Sprintf("Catalog %03d", i)
			if i%2 == 0 {
				l.ClientLabel = new(fmt.Sprintf("Client %03d", i))
			} else {
				l.ClientLabel = nil
			}
		})
		if i < 20 {
			c.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
				q.RepMemberID = rep.ID
				q.Status = models.QuoteNew
				q.TotalCents = 10_000
				q.CreatedAt = now.Add(-time.Duration(i+1) * time.Hour)
			})
		}
	}

	base := fmt.Sprintf("/admin/%d", workspace.ID)
	adminClient := c.ActingAs(admin.User)
	adminClient.Get(base).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		adminClient.Get(base).AssertOK()
	}
}
