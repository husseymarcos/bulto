package feature_test

import (
	"fmt"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestDashboardComparesThisWeekAndScopesRepsToTheirQuotes(t *testing.T) {
	s := newLinksSetup(t)
	now := time.Now()
	repLink := s.createLink(t, func(link *models.CatalogLink) { link.Token = "rep-link" })
	otherLink := s.createLink(t, func(link *models.CatalogLink) {
		link.Token = "other-link"
		link.CreatedByMemberID = s.otherRep.ID
	})

	quote := func(link models.CatalogLink, cents int64, status models.QuoteStatus, at time.Time) {
		s.client.Create(factories.QuoteRequest, func(q *models.QuoteRequest) {
			q.CatalogLink = &link
			q.CatalogLinkID = link.ID
			q.TotalCents = cents
			q.Status = status
			q.CreatedAt = at
		})
	}
	quote(repLink, 10_000, models.QuoteNew, now.Add(-time.Hour))
	quote(repLink, 30_000, models.QuoteClosed, now.AddDate(0, 0, -2))
	quote(otherLink, 50_000, models.QuoteContacted, now.AddDate(0, 0, -1))
	quote(otherLink, 20_000, models.QuoteNew, now.AddDate(0, 0, -10))
	quote(repLink, 0, models.QuoteNew, now.Add(-2*time.Hour))
	for i := range 4 {
		event := models.CatalogEvent{
			WorkspaceID: s.workspace.ID, CatalogLinkID: repLink.ID, EventType: models.EventLinkOpen,
			SessionHash: fmt.Sprintf("s%d", i), OccurredAt: now.Add(-time.Hour),
		}
		event.Metadata.V = map[string]string{}
		if err := model.Create(s.client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertInertia("Admin/Dashboard").
		AssertProp("kpis.quotes.current", 4).
		AssertProp("kpis.quotes.previous", 1).
		AssertProp("kpis.conversion.current", 100).
		AssertProp("kpis.average.current", 30_000).
		AssertProp("revenue.total_cents", 110_000).
		AssertProp("statuses.0.quotes", 3).
		AssertProp("statuses.1.quotes", 1).
		AssertProp("statuses.2.quotes", 1)

	s.repClient().Get(s.base).AssertOK().
		AssertProp("member_role", "rep").
		AssertProp("kpis.quotes.current", 3).
		AssertProp("kpis.conversion.current", 75).
		AssertProp("kpis.average.current", 20_000).
		AssertProp("revenue.total_cents", 40_000).
		AssertProp("by_link.0.quotes", 3)

	for i := range 6 {
		quote(s.createLink(t, func(link *models.CatalogLink) {
			link.Token = fmt.Sprintf("extra-%d", i)
			link.Title = fmt.Sprintf("Extra %d", i)
		}), 1_000, models.QuoteNew, now.Add(-time.Hour))
	}
	s.repClient().Get(s.base).AssertOK().
		AssertProp("by_link.0.quotes", 3).
		AssertProp("by_link.3.label", "Otros").
		AssertProp("by_link.3.quotes", 4)

	stranger := s.client.Create(factories.WorkspaceMember)
	s.client.ActingAs(stranger.User).Get(s.base).AssertNotFound()
	s.client.NewBrowser().Get(s.base).AssertRedirect("/login")
}

func TestDemoSeedFillsTheDashboard(t *testing.T) {
	client := tests.New(t).Seed("demo")

	admin, err := model.Query[models.User]().WhereEq("email", "admin@bulto.test").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := model.Query[models.Workspace]().WhereEq("slug", "distribuidora-andina").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	client.PostJSON("/login", map[string]any{"email": "admin@bulto.test", "password": "password"}).AssertRedirect("/admin")
	page := client.ActingAs(&admin).Get(fmt.Sprintf("/admin/%d", workspace.ID)).AssertOK().AssertInertia("Admin/Dashboard")
	for _, prop := range []string{"kpis.quotes.current", "revenue.total_cents", "activity.6.opens", "by_rep.0.quotes"} {
		if n := page.Prop[int64](prop); n <= 0 {
			t.Errorf("%s = %d, want a positive number", prop, n)
		}
	}
}
