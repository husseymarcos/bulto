package quoteinbox_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/pagination"

	"app/database/factories"
	"app/models"
	"app/quoteinbox"
	"app/tests"
)

type queryRecorder struct {
	mu      sync.Mutex
	active  bool
	queries []db.ExecutedQuery
}

func (r *queryRecorder) Install(_ testing.TB, options *laravel.Options) {
	prev := options.QueryListener
	options.QueryListener = func(ctx context.Context, q db.ExecutedQuery) {
		if prev != nil {
			prev(ctx, q)
		}
		r.mu.Lock()
		if r.active {
			r.queries = append(r.queries, q)
		}
		r.mu.Unlock()
	}
}

func (r *queryRecorder) record(fn func()) []db.ExecutedQuery {
	r.mu.Lock()
	r.queries = nil
	r.active = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active = false
		r.mu.Unlock()
	}()
	fn()
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.queries)
}

func TestEveryReadOfTheInboxAgrees(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	member := func(role models.Role) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = role })
	}
	admin, rep, other := member(models.RoleAdmin), member(models.RoleRep), member(models.RoleRep)
	// Every quote lands in the same instant, so only the id orders them.
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	quote := func(by models.WorkspaceMember, status models.QuoteStatus, cents int64) int64 {
		link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", by),
			func(l *models.CatalogLink) { l.ClientLabel = new(" Kiosco Sur ") })
		return client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID, q.Status, q.TotalCents, q.CreatedAt, q.BuyerName = by.ID, status, cents, at, " "
			// Prices are visible, and zero in the unpriced quote.
			q.Items = db.JSON[[]models.QuoteItem]{V: []models.QuoteItem{{LineTotalCents: cents}}}
		}).ID
	}
	first := quote(rep, models.QuoteNew, 500)
	second := quote(rep, models.QuoteClosed, 0)
	third := quote(other, models.QuoteContacted, 700)
	fourth := quote(rep, models.QuoteNew, 0)

	for _, tc := range []struct {
		name   string
		member models.WorkspaceMember
		counts quoteinbox.Counts
		ids    []int64
	}{
		{"admin", admin, quoteinbox.Counts{All: 4, New: 2, Contacted: 1, Closed: 1}, []int64{fourth, third, second, first}},
		{"rep", rep, quoteinbox.Counts{All: 3, New: 2, Closed: 1}, []int64{fourth, second, first}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, inbox := client.Context(), quoteinbox.For(tc.member)
			counts, err := inbox.Counts(ctx)
			if err != nil || counts != tc.counts {
				t.Errorf("Counts = %+v, %v; want %+v", counts, err, tc.counts)
			}
			if n, err := inbox.Unanswered(ctx); err != nil || n != tc.counts.New {
				t.Errorf("Unanswered = %d, %v; want %d", n, err, tc.counts.New)
			}
			latest, err := inbox.LatestUnanswered(ctx, 1)
			if err != nil || len(latest) != 1 || latest[0].ID != fourth {
				t.Errorf("LatestUnanswered = %+v, %v; want only quote %d", latest, err, fourth)
			}
			var ids []int64
			for number := 1; number <= len(tc.ids); number++ {
				page, _, err := inbox.Page(ctx, "", pagination.Page{Number: number, Size: 1})
				if err != nil {
					t.Fatal(err)
				}
				for _, q := range page.Items() {
					ids = append(ids, q.ID)
					if q.Priced != (q.TotalCents > 0) {
						t.Errorf("quote of %d cents: Priced = %v", q.TotalCents, q.Priced)
					}
					if q.BuyerLabel != "Kiosco Sur" {
						t.Errorf("BuyerLabel = %q, want the link's client", q.BuyerLabel)
					}
				}
			}
			if !slices.Equal(ids, tc.ids) {
				t.Errorf("pages list %v, want %v", ids, tc.ids)
			}
		})
	}
}

func TestCountsSingleQuery(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)

	workspace := client.Create(factories.Workspace)
	otherWorkspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	otherList := client.Create(factories.PriceList.Recycle(otherWorkspace))

	member := func(ws models.Workspace, role models.Role) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.Recycle(ws), func(m *models.WorkspaceMember) { m.Role = role })
	}
	admin := member(workspace, models.RoleAdmin)
	rep := member(workspace, models.RoleRep)
	emptyRep := member(workspace, models.RoleRep)
	otherRep := member(workspace, models.RoleRep)
	foreignRep := member(otherWorkspace, models.RoleRep)

	assertCounts := func(t *testing.T, m models.WorkspaceMember, want quoteinbox.Counts) {
		t.Helper()
		ctx := client.Context()
		var got quoteinbox.Counts
		var err error
		queries := rec.record(func() {
			got, err = quoteinbox.For(m).Counts(ctx)
		})
		if err != nil {
			t.Fatalf("Counts() error = %v", err)
		}
		if got != want {
			t.Errorf("Counts() = %+v, want %+v", got, want)
		}
		if len(queries) != 1 {
			t.Errorf("Counts() ran %d SQL queries, want 1: %v", len(queries), queries)
		}
	}

	t.Run("empty workspace admin", func(t *testing.T) {
		assertCounts(t, admin, quoteinbox.Counts{})
	})
	t.Run("empty workspace rep", func(t *testing.T) {
		assertCounts(t, rep, quoteinbox.Counts{})
	})

	quote := func(ws models.Workspace, pl models.PriceList, by models.WorkspaceMember, status models.QuoteStatus) {
		link := client.Create(factories.CatalogLink.Recycle(ws).Recycle(pl).For("created_by_member", by))
		client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = by.ID
			q.Status = status
		})
	}
	quote(workspace, list, rep, models.QuoteNew)
	quote(workspace, list, rep, models.QuoteNew)
	quote(workspace, list, rep, models.QuoteClosed)
	quote(workspace, list, otherRep, models.QuoteContacted)
	quote(otherWorkspace, otherList, foreignRep, models.QuoteNew)

	t.Run("populated admin", func(t *testing.T) {
		assertCounts(t, admin, quoteinbox.Counts{All: 4, New: 2, Contacted: 1, Closed: 1})
	})
	t.Run("populated rep", func(t *testing.T) {
		assertCounts(t, rep, quoteinbox.Counts{All: 3, New: 2, Contacted: 0, Closed: 1})
	})
	t.Run("populated rep with zero quotes", func(t *testing.T) {
		assertCounts(t, emptyRep, quoteinbox.Counts{})
	})
}

// TestUnansweredCapped pins the cap the nav badge relies on: below the cap
// it is the exact count for that member, at and above it returns the cap.
// 100 still renders "99+" in the UI (Count in ui.tsx and MobileNav's
// NewBadge both switch at value > 99), and 99 renders "99".
func TestUnansweredCapped(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	foreign := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	foreignList := client.Create(factories.PriceList.Recycle(foreign))
	member := func(ws models.Workspace, role models.Role) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.Recycle(ws), func(m *models.WorkspaceMember) { m.Role = role })
	}
	admin := member(workspace, models.RoleAdmin)
	rep := member(workspace, models.RoleRep)
	otherRep := member(workspace, models.RoleRep)
	foreignRep := member(foreign, models.RoleRep)
	repLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep))
	otherLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", otherRep))
	foreignLink := client.Create(factories.CatalogLink.Recycle(foreign).Recycle(foreignList).For("created_by_member", foreignRep))
	ctx := client.Context()

	capped := func(m models.WorkspaceMember, limit int) int {
		t.Helper()
		n, err := quoteinbox.For(m).UnansweredCapped(ctx, limit)
		if err != nil {
			t.Fatalf("UnansweredCapped(%d) error = %v", limit, err)
		}
		return n
	}
	exact := func(m models.WorkspaceMember) int {
		t.Helper()
		n, err := quoteinbox.For(m).Unanswered(ctx)
		if err != nil {
			t.Fatalf("Unanswered() error = %v", err)
		}
		return n
	}

	if got := capped(admin, 100); got != 0 {
		t.Errorf("empty workspace: admin UnansweredCapped(100) = %d, want 0", got)
	}
	if got := capped(rep, 100); got != 0 {
		t.Errorf("empty workspace: rep UnansweredCapped(100) = %d, want 0", got)
	}

	seedQuotes(t, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteNew, 99)
	seedQuotes(t, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteContacted, 3)
	seedQuotes(t, ctx, workspace.ID, otherLink.ID, otherRep.ID, models.QuoteNew, 5)
	seedQuotes(t, ctx, foreign.ID, foreignLink.ID, foreignRep.ID, models.QuoteNew, 7)

	// Below the cap the capped count is exact for the member: the rep
	// excludes the other rep's quotes, non-new quotes never count, and the
	// foreign workspace is invisible to both.
	if got := capped(rep, 100); got != 99 {
		t.Errorf("rep UnansweredCapped(100) = %d, want 99", got)
	}
	if got := capped(admin, 200); got != 104 {
		t.Errorf("admin UnansweredCapped(200) = %d, want 104 (99 rep + 5 other)", got)
	}
	if got := exact(admin); got != 104 {
		t.Errorf("admin Unanswered = %d, want 104", got)
	}

	// Exactly at the cap, then one past it: both return the cap.
	seedQuotes(t, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteNew, 1)
	if got := capped(rep, 100); got != 100 {
		t.Errorf("rep at exactly 100 new: UnansweredCapped(100) = %d, want 100", got)
	}
	seedQuotes(t, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteNew, 1)
	if got := capped(rep, 100); got != 100 {
		t.Errorf("rep at 101 new: UnansweredCapped(100) = %d, want 100", got)
	}
	if got := exact(rep); got != 101 {
		t.Errorf("rep Unanswered = %d, want 101", got)
	}
	if got := capped(admin, 100); got != 100 {
		t.Errorf("admin UnansweredCapped(100) = %d, want 100", got)
	}

	// A limit above the actual count returns the actual count; tiny and
	// non-positive limits return the limit (or 0).
	if got := capped(rep, 500); got != 101 {
		t.Errorf("rep UnansweredCapped(500) = %d, want 101", got)
	}
	if got := capped(admin, 2); got != 2 {
		t.Errorf("admin UnansweredCapped(2) = %d, want 2", got)
	}
	if got := capped(admin, 0); got != 0 {
		t.Errorf("admin UnansweredCapped(0) = %d, want 0", got)
	}
	if got := capped(admin, -1); got != 0 {
		t.Errorf("admin UnansweredCapped(-1) = %d, want 0", got)
	}

	// The quotes page keeps its exact tallies: Counts is untouched by the cap.
	counts, err := quoteinbox.For(admin).Counts(ctx)
	if err != nil {
		t.Fatalf("Counts() error = %v", err)
	}
	if counts.New != 106 || counts.Contacted != 3 {
		t.Errorf("admin Counts = %+v, want New=106 Contacted=3 (exact, uncapped)", counts)
	}
}

func BenchmarkCounts(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleRep })
	otherRep := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleRep })

	repLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep))
	otherLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", otherRep))

	statuses := quoteinbox.Statuses
	for n := range 600 {
		status := statuses[n%len(statuses)]
		link, by := repLink, rep
		if n%2 == 1 {
			link, by = otherLink, otherRep
		}
		client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = by.ID
			q.Status = status
		})
	}

	ctx := client.Context()
	for _, tc := range []struct {
		name  string
		inbox quoteinbox.Inbox
	}{
		{"admin", quoteinbox.For(admin)},
		{"rep", quoteinbox.For(rep)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := tc.inbox.Counts(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// seedQuotes bulk-inserts n quotes of one status on one link, attributing
// them to one rep, in chunked INSERTs instead of row-by-row factories.
func seedQuotes(t testing.TB, ctx context.Context, workspaceID, linkID, repID int64, status models.QuoteStatus, n int) {
	t.Helper()
	now := time.Now().UTC()
	const chunkSize = 200
	const columns = 11
	for start := 0; start < n; start += chunkSize {
		end := min(start+chunkSize, n)
		var sql strings.Builder
		sql.WriteString("insert into quote_requests (workspace_id, catalog_link_id, rep_member_id, buyer_name, buyer_phone, currency, total_cents, items_json, status, created_at, updated_at) values ")
		args := make([]any, 0, (end-start)*columns)
		for range end - start {
			sql.WriteString("(?,?,?,?,?,?,?,?,?,?,?),")
			args = append(args,
				workspaceID, linkID, repID,
				"Comprador", "1100000000", string(models.ARS), int64(0), "[]", string(status), now, now,
			)
		}
		stmt := strings.TrimSuffix(sql.String(), ",")
		if _, err := db.Exec(ctx, stmt, args...); err != nil {
			t.Fatalf("seed %d %s quotes: %v", n, status, err)
		}
	}
}

// BenchmarkUnansweredCapped pits the exact unanswered count against the
// capped one on a workspace with 50k new quotes: the badge stops at 100, so
// the capped read must not scan all of them on every admin visit.
func BenchmarkUnansweredCapped(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleRep })
	repLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep))

	ctx := client.Context()
	const newQuotes = 50_000
	seedQuotes(b, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteNew, newQuotes)
	seedQuotes(b, ctx, workspace.ID, repLink.ID, rep.ID, models.QuoteContacted, 5_000)

	adminInbox := quoteinbox.For(admin)
	if got, err := adminInbox.Unanswered(ctx); err != nil || got != newQuotes {
		b.Fatalf("fixture: admin Unanswered = %d, %v; want %d", got, err, newQuotes)
	}
	if got, err := adminInbox.UnansweredCapped(ctx, 100); err != nil || got != 100 {
		b.Fatalf("fixture: admin UnansweredCapped(100) = %d, %v; want 100", got, err)
	}

	for _, tc := range []struct {
		name  string
		inbox quoteinbox.Inbox
	}{
		{"admin", adminInbox},
		{"rep", quoteinbox.For(rep)},
	} {
		b.Run(tc.name+"/exact", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := tc.inbox.Unanswered(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"/capped", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := tc.inbox.UnansweredCapped(ctx, 100); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestPageSingleQuery(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)

	workspace := client.Create(factories.Workspace)
	otherWorkspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	otherList := client.Create(factories.PriceList.Recycle(otherWorkspace))

	member := func(ws models.Workspace, role models.Role, userName string) models.WorkspaceMember {
		user := client.Create(factories.User, func(u *models.User) { u.Name = userName })
		m := client.Create(factories.WorkspaceMember.Recycle(ws).For("user", user), func(m *models.WorkspaceMember) {
			m.Role = role
		})
		m.User = &user
		return m
	}
	admin := member(workspace, models.RoleAdmin, "Admin Ana")
	rep := member(workspace, models.RoleRep, "Rep Bruno")
	otherRep := member(workspace, models.RoleRep, "Rep Carla")
	emptyRep := member(workspace, models.RoleRep, "Rep Diego")
	foreignRep := member(otherWorkspace, models.RoleRep, "Rep Foreign")

	repLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep), func(l *models.CatalogLink) {
		l.Title = "Lista Mayorista"
		l.ClientLabel = new("Kiosco Norte")
	})
	otherLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", otherRep), func(l *models.CatalogLink) {
		l.Title = "Lista Especial"
		l.ClientLabel = nil
	})
	foreignLink := client.Create(factories.CatalogLink.Recycle(otherWorkspace).Recycle(otherList).For("created_by_member", foreignRep))

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	createQuote := func(link models.CatalogLink, by models.WorkspaceMember, status models.QuoteStatus, at time.Time, buyerName string) models.QuoteRequest {
		return client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = by.ID
			q.Status = status
			q.CreatedAt = at
			q.UpdatedAt = at
			q.BuyerName = buyerName
		})
	}

	// q1..q5 in workspace (q3 and q4 share CreatedAt to test id DESC tie-breaking).
	q1 := createQuote(repLink, rep, models.QuoteNew, base.Add(1*time.Minute), "")
	q2 := createQuote(otherLink, otherRep, models.QuoteClosed, base.Add(2*time.Minute), "Comprador Dos")
	q3 := createQuote(repLink, rep, models.QuoteContacted, base.Add(3*time.Minute), "Comprador Tres")
	q4 := createQuote(otherLink, otherRep, models.QuoteNew, base.Add(3*time.Minute), "Comprador Cuatro")
	q5 := createQuote(repLink, rep, models.QuoteNew, base.Add(4*time.Minute), "")
	// Foreign workspace quote must never appear.
	createQuote(foreignLink, foreignRep, models.QuoteNew, base.Add(5*time.Minute), "Foreign")

	adminCounts := quoteinbox.Counts{All: 5, New: 3, Contacted: 1, Closed: 1}
	repCounts := quoteinbox.Counts{All: 3, New: 2, Contacted: 1}
	for _, tc := range []struct {
		name        string
		member      models.WorkspaceMember
		status      models.QuoteStatus
		number      int
		ids         []int64
		more        bool
		counts      quoteinbox.Counts
		wantQueries int
	}{
		{"admin", admin, "", 1, []int64{q5.ID, q4.ID}, true, adminCounts, 1},
		{"admin second", admin, "", 2, []int64{q3.ID, q2.ID}, true, adminCounts, 1},
		{"admin filtered", admin, models.QuoteNew, 1, []int64{q5.ID, q4.ID}, true, adminCounts, 1},
		{"admin filtered second", admin, models.QuoteNew, 2, []int64{q1.ID}, false, adminCounts, 1},
		{"rep", rep, "", 1, []int64{q5.ID, q3.ID}, true, repCounts, 1},
		{"rep second", rep, "", 2, []int64{q1.ID}, false, repCounts, 1},
		{"rep filtered", rep, models.QuoteNew, 1, []int64{q5.ID, q1.ID}, false, repCounts, 1},
		// Empty pages ride the pivot guard row: still one statement, with
		// the counts it carries (zero when nothing is visible).
		{"empty", emptyRep, "", 1, nil, false, quoteinbox.Counts{}, 1},
		// A status the rep has none of: the page is empty but the counts
		// are not, all from the same statement.
		{"rep filtered empty", rep, models.QuoteClosed, 1, nil, false, repCounts, 1},
		// A page past the end: empty page, real counts, no more pages.
		{"admin past end", admin, "", 99, nil, false, adminCounts, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *pagination.SimplePaginator[quoteinbox.PageQuote]
			var err error
			var counts quoteinbox.Counts
			queries := rec.record(func() {
				got, counts, err = quoteinbox.For(tc.member).Page(client.Context(), tc.status, pagination.Page{Number: tc.number, Size: 2})
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(queries) != tc.wantQueries {
				t.Errorf("Page ran %d queries, want %d", len(queries), tc.wantQueries)
			}
			if counts != tc.counts {
				t.Errorf("counts = %+v, want %+v", counts, tc.counts)
			}
			var ids []int64
			for _, item := range got.Items() {
				ids = append(ids, item.ID)
				if item.ID == q5.ID {
					if item.CatalogLink == nil || item.CatalogLink.Title != repLink.Title || item.BuyerLabel != "Kiosco Norte" {
						t.Errorf("link = %+v, buyer = %q", item.CatalogLink, item.BuyerLabel)
					}
					if item.RepMember == nil || item.RepMember.ID != rep.ID || item.RepMember.User == nil || item.RepMember.User.Name != rep.User.Name {
						t.Errorf("rep = %+v, want Rep Bruno", item.RepMember)
					}
				}
			}
			if !slices.Equal(ids, tc.ids) || got.HasMorePages() != tc.more {
				t.Errorf("got %v, more=%v, want %v, more=%v", ids, got.HasMorePages(), tc.ids, tc.more)
			}
		})
	}
}

func BenchmarkQuoteInboxPage(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleRep })
	otherRep := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleRep })

	repLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep))
	otherLink := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", otherRep))

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	statuses := quoteinbox.Statuses
	for n := range 600 {
		status := statuses[n%len(statuses)]
		link, by := repLink, rep
		if n%2 == 1 {
			link, by = otherLink, otherRep
		}
		at := base.Add(time.Duration(n) * time.Minute)
		client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.RepMemberID = by.ID
			q.Status = status
			q.CreatedAt = at
			q.UpdatedAt = at
		})
	}

	ctx := client.Context()
	page := pagination.Page{Number: 1, Size: 30}
	for _, tc := range []struct {
		name   string
		inbox  quoteinbox.Inbox
		status models.QuoteStatus
	}{
		{"admin_unfiltered", quoteinbox.For(admin), ""},
		{"admin_filtered", quoteinbox.For(admin), models.QuoteNew},
		{"rep_unfiltered", quoteinbox.For(rep), ""},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := tc.inbox.Page(ctx, tc.status, page); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
