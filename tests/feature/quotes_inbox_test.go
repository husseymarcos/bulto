package feature_test

import (
	"fmt"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
)

// TestQuotesIndexCountsFollowVisibility checks the per-status tallies the
// Pedidos filter tabs render: admins count every quote in the workspace,
// reps only their own, and picking a filter never shrinks the totals.
func TestQuotesIndexCountsFollowVisibility(t *testing.T) {
	s := newLinksSetup(t)
	repLink := s.client.Create(factories.CatalogLink.
		For("created_by_member", s.rep).For("price_list", s.list))
	otherLink := s.client.Create(factories.CatalogLink.
		For("created_by_member", s.otherRep).For("price_list", s.list))

	quote := func(link models.CatalogLink, status models.QuoteStatus) {
		s.client.Create(factories.QuoteRequest.For("catalog_link", link),
			func(q *models.QuoteRequest) { q.Status = status })
	}
	quote(repLink, models.QuoteNew)
	quote(repLink, models.QuoteNew)
	quote(repLink, models.QuoteContacted)
	quote(otherLink, models.QuoteClosed)

	url := s.base + "/quotes"
	s.client.ActingAs(s.admin.User).Get(url).AssertOK().AssertInertia("Admin/Quotes").
		AssertProp("counts.all", 4).
		AssertProp("counts.new", 2).
		AssertProp("counts.contacted", 1).
		AssertProp("counts.closed", 1)
	s.repClient().Get(url).AssertOK().AssertInertia("Admin/Quotes").
		AssertProp("counts.all", 3).
		AssertProp("counts.new", 2).
		AssertProp("counts.contacted", 1).
		AssertProp("counts.closed", 0)
	s.client.ActingAs(s.admin.User).Get(url+"?status=closed").AssertOK().
		AssertInertia("Admin/Quotes").
		AssertProp("filter", "closed").
		AssertProp("counts.all", 4).
		AssertProp("counts.closed", 1).
		AssertProp("quotes.data.0.status", "closed")
}

// TestQuotesIndexAdminPagesMergeStatusesInOrder guards the merged
// per-status page an admin gets without a status filter: 35 quotes
// whose statuses interleave in created_at order must still page as one
// newest-first stream (30 then the remaining 5), with the same counts
// on every page.
func TestQuotesIndexAdminPagesMergeStatusesInOrder(t *testing.T) {
	s := newLinksSetup(t)
	link := s.client.Create(factories.CatalogLink.
		For("created_by_member", s.rep).For("price_list", s.list))
	cycle := []models.QuoteStatus{models.QuoteNew, models.QuoteClosed, models.QuoteNew, models.QuoteContacted, models.QuoteClosed}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]int64, 0, 35)
	for i := range 35 {
		at := base.Add(time.Duration(i) * time.Minute)
		quote := s.client.Create(factories.QuoteRequest.For("catalog_link", link),
			func(q *models.QuoteRequest) {
				q.Status = cycle[i%len(cycle)]
				q.CreatedAt = at
				q.UpdatedAt = at
			})
		ids = append(ids, quote.ID)
	}

	url := s.base + "/quotes"
	page1 := s.client.ActingAs(s.admin.User).Get(url).AssertOK().AssertInertia("Admin/Quotes").
		AssertProp("counts.all", 35).
		AssertProp("quotes.data.0.id", ids[34]).
		AssertProp("quotes.data.0.status", cycle[34%len(cycle)]).
		AssertProp("quotes.data.29.id", ids[5])
	if got := fmt.Sprint(page1.Prop[int]("quotes.data.1.id")); got != fmt.Sprint(ids[33]) {
		t.Fatalf("page 1 second row id = %s, want %d", got, ids[33])
	}
	s.client.ActingAs(s.admin.User).Get(url+"?page=2").AssertOK().AssertInertia("Admin/Quotes").
		AssertProp("counts.all", 35).
		AssertProp("quotes.data.0.id", ids[4]).
		AssertProp("quotes.data.4.id", ids[0]).
		AssertProp("quotes.data.4.status", cycle[0])
}
