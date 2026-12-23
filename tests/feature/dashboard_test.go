package feature_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/intent"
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
		AssertProp("new_quotes", 3).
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
		AssertProp("new_quotes", 2).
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

// The dashboard reads quotes through a lean projection (no items JSON, no
// buyer fields), so bucketing must stay exact for quotes that carry items,
// foreign-currency totals, and timestamps on day/week edges. The
// same session hash in both weeks counts in each week's distinct total.
func TestDashboardBucketsLeanQuoteRowsAtEdges(t *testing.T) {
	s := newLinksSetup(t)
	now := time.Now()
	tomorrow := intent.DayStart(now).AddDate(0, 0, 1)
	weekAgo := tomorrow.AddDate(0, 0, -7)
	link := s.createLink(t, func(link *models.CatalogLink) { link.Token = "edge-link" })

	quote := func(cents int64, currency models.Currency, status models.QuoteStatus, at time.Time) {
		s.client.Create(factories.QuoteRequest, func(q *models.QuoteRequest) {
			q.CatalogLink = &link
			q.CatalogLinkID = link.ID
			q.TotalCents = cents
			q.Currency = currency
			q.Status = status
			q.CreatedAt = at
			q.Items.V = []models.QuoteItem{{ProductID: s.products[0].ID, SKU: s.products[0].SKU}}
		})
	}
	quote(10_000, models.ARS, models.QuoteNew, weekAgo)                           // current week, first instant
	quote(30_000, models.ARS, models.QuoteContacted, weekAgo.Add(-time.Minute))   // previous week
	quote(99_900, models.ARS, models.QuoteNew, tomorrow)                          // excluded: window end
	quote(50_000, models.USD, models.QuoteClosed, now.Add(-time.Hour))            // counts, no value
	quote(7_000, models.ARS, models.QuoteNew, tomorrow.AddDate(0, 0, -49))        // activity week 0, previous series
	quote(9_000, models.ARS, models.QuoteNew, tomorrow.AddDate(0, 0, -42))        // activity week 1, previous series
	quote(11_000, models.ARS, models.QuoteContacted, tomorrow.AddDate(0, 0, -30)) // series day 0, status

	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "cur1", now.Add(-time.Hour))
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "shared", now.Add(-time.Hour))
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "shared", now.AddDate(0, 0, -8))
	seedIntentEvent(t, s, link, nil, models.EventLinkOpen, "prev1", now.AddDate(0, 0, -8))

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertInertia("Admin/Dashboard").
		AssertProp("kpis.quotes.current", 2).
		AssertProp("kpis.quotes.previous", 1).
		AssertProp("kpis.conversion.current", 100).
		AssertProp("kpis.conversion.previous", 50).
		AssertProp("kpis.average.current", 10_000).
		AssertProp("kpis.average.previous", 30_000).
		AssertProp("revenue.total_cents", 51_000).
		AssertProp("revenue.previous_cents", 16_000).
		AssertProp("revenue.points.0.total_cents", 11_000).
		AssertProp("statuses.0.quotes", 1).
		AssertProp("statuses.1.quotes", 2).
		AssertProp("statuses.2.quotes", 1).
		AssertProp("activity.0.quotes", 1).
		AssertProp("activity.1.quotes", 1).
		AssertProp("activity.6.quotes", 2)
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

	products, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	photographed, err := model.Query[models.ProductImage]().WhereEq("workspace_id", workspace.ID).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if products == 0 || photographed != products {
		t.Errorf("demo seed attached %d photos to %d products, want one each", photographed, products)
	}
}

func TestWorkspaceSwitcherShowsOnlyForMembersOfSeveralWorkspaces(t *testing.T) {
	s := newLinksSetup(t)
	s.client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) {
		m.UserID = s.admin.User.ID
		m.Active = false
	})

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertProp("many_workspaces", false)

	s.client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) {
		m.UserID = s.admin.User.ID
	})
	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertProp("many_workspaces", true)
}

func TestCompanyListShowsEachCompanyWithItsLogoAndRole(t *testing.T) {
	s := newLinksSetup(t)
	admin := s.client.ActingAs(s.admin.User)
	admin.Upload(s.base+"/brand", url.Values{"_method": {"PUT"}}, webtest.FakeImage("logo", "logo.png", 800, 200))
	other := s.client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) {
		m.UserID = s.admin.User.ID
		m.Role = models.RoleRep
	})

	admin.Get("/admin").AssertOK().AssertInertia("Admin/Workspaces").
		AssertProp("companies.0.name", s.workspace.Name).
		AssertProp("companies.0.role", "admin").
		AssertProp("companies.0.logo.width", int64(512)).
		AssertProp("companies.1.id", other.WorkspaceID).
		AssertProp("companies.1.role", "rep").
		AssertProp("companies.1.logo", nil)
}
