package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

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
		AssertProp("quotes.data.0.catalog_link.title", link.Title).
		AssertProp("quotes.data.0.rep_member.user.name", s.rep.User.Name).
		AssertPropMissing("quotes.data.0.catalog_link.token").
		AssertPropMissing("quotes.data.0.rep_member.user.email").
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

// TestSharedNewQuotesCapsAt100 pins the shared nav-badge prop: with 101 new
// quotes the bootstrap share stops at the 100 cap instead of counting every
// one, for admins and for the rep who owns them alike. The UI renders any
// value over 99 as "99+", so 100 displays identically to the exact count.
func TestSharedNewQuotesCapsAt100(t *testing.T) {
	s := newLinksSetup(t)
	link := s.client.Create(factories.CatalogLink.
		For("created_by_member", s.rep).For("price_list", s.list))

	ctx := s.client.Context()
	now := time.Now().UTC()
	var sql strings.Builder
	sql.WriteString("insert into quote_requests (workspace_id, catalog_link_id, rep_member_id, buyer_name, buyer_phone, currency, total_cents, items_json, status, created_at, updated_at) values ")
	args := make([]any, 0, 101*11)
	for i := range 101 {
		if i > 0 {
			sql.WriteByte(',')
		}
		sql.WriteString("(?,?,?,?,?,?,?,?,?,?,?)")
		args = append(args,
			s.workspace.ID, link.ID, s.rep.ID,
			"Comprador", "1100000000", string(models.ARS), int64(0), "[]", string(models.QuoteNew), now, now,
		)
	}
	if _, err := db.Exec(ctx, sql.String(), args...); err != nil {
		t.Fatalf("seed 101 new quotes: %v", err)
	}

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertProp("new_quotes", 100)
	s.repClient().Get(s.base).AssertOK().AssertProp("new_quotes", 100)
}

// TestQuotesIndexDeduplicatesNewQuotesQuery verifies that GET /admin/{workspace}/quotes
// reuses counts.New for the shared new_quotes nav badge instead of running a duplicate
// quote_requests COUNT query in bootstrap.share, for both admins and reps, on full
// visits and partial reloads.
func TestQuotesIndexDeduplicatesNewQuotesQuery(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	repMember := client.Create(factories.WorkspaceMember.Recycle(workspace))
	otherRep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	repLink := client.Create(factories.CatalogLink.For("created_by_member", repMember).For("price_list", list))
	otherLink := client.Create(factories.CatalogLink.For("created_by_member", otherRep).For("price_list", list))

	createQuote := func(link models.CatalogLink, status models.QuoteStatus) {
		client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.Status = status
		})
	}
	createQuote(repLink, models.QuoteNew)
	createQuote(repLink, models.QuoteNew)
	createQuote(repLink, models.QuoteContacted)
	createQuote(otherLink, models.QuoteNew)
	createQuote(otherLink, models.QuoteClosed)

	url := fmt.Sprintf("/admin/%d/quotes", workspace.ID)

	type inertiaPage struct {
		Version string                     `json:"version"`
		Props   map[string]json.RawMessage `json:"props"`
	}
	extractVersion := func(html string) string {
		_, rest, ok := strings.Cut(html, `type="application/json">`)
		if !ok {
			t.Fatalf("could not find inertia page payload in HTML")
		}
		encoded, _, _ := strings.Cut(rest, "</script>")
		var page inertiaPage
		if err := json.Unmarshal([]byte(encoded), &page); err != nil {
			t.Fatalf("unmarshal inertia page: %v", err)
		}
		return page.Version
	}

	// 1. Admin full visit: counts.new = 3, new_quotes = 3.
	// Expect 2 quote_requests mentions: the page statement (counts pivot
	// folded in) + the combined badge scalar from bootstrap.share (one trip
	// for both badges; no separate Counts GROUP BY or Unanswered query).
	adminAuthed := client.ActingAs(adminMember.User).WithoutRedirects()
	startCapture()
	adminResp := adminAuthed.Get(url).AssertOK().AssertInertia("Admin/Quotes")
	adminQueries := stopCapture()
	t.Logf("Admin full GET /quotes: total=%d quote_requests=%d",
		len(adminQueries), countTableSelects(adminQueries, "quote_requests"))
	adminResp.
		AssertProp("counts.new", 3).
		AssertProp("new_quotes", 3)
	if got := countTableSelects(adminQueries, "quote_requests"); got != 2 {
		t.Errorf("admin full GET /quotes queried quote_requests %d times, want 2 (page with folded counts + combined badge scalar, no duplicate Unanswered)\nqueries:\n%s",
			got, strings.Join(adminQueries, "\n"))
	}

	// 2. Admin partial reload requesting only new_quotes: still returns 3 without Unanswered.
	adminVersion := extractVersion(adminResp.Body)
	startCapture()
	adminPartialBody := adminAuthed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", adminVersion).
		WithHeader("X-Inertia-Partial-Component", "Admin/Quotes").
		WithHeader("X-Inertia-Partial-Data", "new_quotes").
		Get(url).AssertOK().Body
	adminPartialQueries := stopCapture()
	t.Logf("Admin partial reload (new_quotes): total=%d quote_requests=%d",
		len(adminPartialQueries), countTableSelects(adminPartialQueries, "quote_requests"))
	var adminPartial inertiaPage
	if err := json.Unmarshal([]byte(adminPartialBody), &adminPartial); err != nil {
		t.Fatalf("unmarshal admin partial page: %v", err)
	}
	if got := string(adminPartial.Props["new_quotes"]); got != "3" {
		t.Errorf("admin partial new_quotes = %s, want 3", got)
	}
	if got := countTableSelects(adminPartialQueries, "quote_requests"); got != 1 {
		t.Errorf("admin partial reload (new_quotes) queried quote_requests %d times, want 1 (no duplicate Unanswered)\nqueries:\n%s",
			got, strings.Join(adminPartialQueries, "\n"))
	}

	// 3. Rep full visit: counts.new = 2, new_quotes = 2.
	// Expect 2 quote_requests mentions: the page statement (counts pivot
	// folded in) + the combined badge scalar (one trip for both badges, no
	// separate Counts GROUP BY or Unanswered COUNT(*) query).
	repAuthed := client.ActingAs(repMember.User).WithoutRedirects()
	startCapture()
	repResp := repAuthed.Get(url).AssertOK().AssertInertia("Admin/Quotes")
	repQueries := stopCapture()
	t.Logf("Rep full GET /quotes: total=%d quote_requests=%d",
		len(repQueries), countTableSelects(repQueries, "quote_requests"))
	repResp.
		AssertProp("counts.new", 2).
		AssertProp("new_quotes", 2)
	if got := countTableSelects(repQueries, "quote_requests"); got != 2 {
		t.Errorf("rep full GET /quotes queried quote_requests %d times, want 2 (page with folded counts + combined badge scalar, no duplicate Unanswered)\nqueries:\n%s",
			got, strings.Join(repQueries, "\n"))
	}

	// 4. Rep partial reload requesting only new_quotes: still returns 2 without Unanswered.
	repVersion := extractVersion(repResp.Body)
	startCapture()
	repPartialBody := repAuthed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", repVersion).
		WithHeader("X-Inertia-Partial-Component", "Admin/Quotes").
		WithHeader("X-Inertia-Partial-Data", "new_quotes").
		Get(url).AssertOK().Body
	repPartialQueries := stopCapture()
	t.Logf("Rep partial reload (new_quotes): total=%d quote_requests=%d",
		len(repPartialQueries), countTableSelects(repPartialQueries, "quote_requests"))
	var repPartial inertiaPage
	if err := json.Unmarshal([]byte(repPartialBody), &repPartial); err != nil {
		t.Fatalf("unmarshal rep partial page: %v", err)
	}
	if got := string(repPartial.Props["new_quotes"]); got != "2" {
		t.Errorf("rep partial new_quotes = %s, want 2", got)
	}
	if got := countTableSelects(repPartialQueries, "quote_requests"); got != 1 {
		t.Errorf("rep partial reload (new_quotes) queried quote_requests %d times, want 1 (no duplicate Unanswered)\nqueries:\n%s",
			got, strings.Join(repPartialQueries, "\n"))
	}
}
