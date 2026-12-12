package feature_test

import (
	"testing"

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
