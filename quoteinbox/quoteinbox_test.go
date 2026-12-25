package quoteinbox_test

import (
	"context"
	"slices"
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
				page, err := inbox.Page(ctx, "", pagination.Page{Number: number, Size: 1})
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
