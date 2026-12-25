package partnerinvite_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/partnerinvite"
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

func TestShowQueryCounts(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})
	rep1 := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	rep2 := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep1))
	quote := client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.RepMemberID = rep1.ID
		q.Status = models.QuoteNew
	})

	// Second workspace for the same admin without a sales team.
	soloWorkspace := client.Create(factories.Workspace)
	soloAdmin := client.Create(factories.WorkspaceMember.Recycle(soloWorkspace).For("user", admin.User), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})

	assertShow := func(t *testing.T, member models.WorkspaceMember, want bool, wantQueries int) {
		t.Helper()
		var got bool
		var err error
		queries := rec.record(func() {
			got, err = partnerinvite.Show(ctx, member)
		})
		if err != nil {
			t.Fatalf("Show() error = %v", err)
		}
		if got != want {
			t.Errorf("Show() = %v, want %v", got, want)
		}
		if len(queries) != wantQueries {
			t.Errorf("Show() ran %d SQL queries, want %d: %v", len(queries), wantQueries, queries)
		}
	}

	t.Run("rep skips all queries", func(t *testing.T) {
		assertShow(t, rep1, false, 0)
	})

	t.Run("ineligible admin without closed quote", func(t *testing.T) {
		assertShow(t, admin, false, 2)
	})

	// Close the quote so the workspace becomes eligible.
	if err := model.Update(ctx, &quote, db.Values{"status": models.QuoteClosed}); err != nil {
		t.Fatal(err)
	}

	t.Run("first-time eligible admin creates invite row", func(t *testing.T) {
		var got bool
		var err error
		queries := rec.record(func() {
			got, err = partnerinvite.Show(ctx, admin)
		})
		if err != nil {
			t.Fatalf("Show() error = %v", err)
		}
		if !got {
			t.Fatalf("Show() = false, want true")
		}
		// 1 lookup + 1 combined eligibility check + FirstOrCreate (lookup + savepoint + insert + release).
		if len(queries) != 6 {
			t.Errorf("Show() ran %d SQL queries, want 6: %v", len(queries), queries)
		}
		invite, err := model.Query[models.PartnerInvite]().WhereEq("user_id", admin.UserID).Sole(ctx)
		if err != nil {
			t.Fatalf("expected partner_invites row: %v", err)
		}
		if invite.DismissedAt != nil {
			t.Fatalf("expected DismissedAt == nil, got %v", invite.DismissedAt)
		}
	})

	t.Run("non-dismissed eligible admin", func(t *testing.T) {
		assertShow(t, admin, true, 2)
	})

	t.Run("non-dismissed admin in workspace without team", func(t *testing.T) {
		// Must not short-circuit to true just because a non-dismissed invite row exists.
		assertShow(t, soloAdmin, false, 2)
	})

	t.Run("non-dismissed admin after losing a rep", func(t *testing.T) {
		if err := model.Update(ctx, &rep2, db.Values{"active": false}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := model.Update(ctx, &rep2, db.Values{"active": true}); err != nil {
				t.Fatal(err)
			}
		}()
		assertShow(t, admin, false, 2)
	})

	t.Run("dismissed admin", func(t *testing.T) {
		if err := partnerinvite.Dismiss(ctx, admin.UserID); err != nil {
			t.Fatal(err)
		}
		assertShow(t, admin, false, 1)
	})
}

func TestShowConcurrentFirstTime(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})
	rep1 := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	_ = client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep1))
	client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.RepMemberID = rep1.ID
		q.Status = models.QuoteClosed
	})

	const workers = 4
	start := make(chan struct{})
	errs := make(chan error, workers)
	results := make(chan bool, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			shown, err := partnerinvite.Show(db.Concurrent(ctx), admin)
			errs <- err
			results <- shown
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	close(results)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Show() error = %v", err)
		}
	}
	for shown := range results {
		if !shown {
			t.Errorf("concurrent Show() = false, want true")
		}
	}
	count, err := model.Query[models.PartnerInvite]().WhereEq("user_id", admin.UserID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("partner_invites count = %d, want 1", count)
	}
}

func BenchmarkShow(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	eligibleAdmin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})
	dismissedAdmin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})
	rep1 := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	_ = client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleRep
	})
	link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", rep1))
	client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.RepMemberID = rep1.ID
		q.Status = models.QuoteClosed
	})

	// Seed existing invite rows for steady-state benchmarks.
	if shown, err := partnerinvite.Show(ctx, eligibleAdmin); err != nil || !shown {
		b.Fatalf("seed eligibleAdmin: shown=%v err=%v", shown, err)
	}
	if err := partnerinvite.Dismiss(ctx, dismissedAdmin.UserID); err != nil {
		b.Fatalf("seed dismissedAdmin: %v", err)
	}

	ineligibleWorkspace := client.Create(factories.Workspace)
	ineligibleAdmin := client.Create(factories.WorkspaceMember.Recycle(ineligibleWorkspace), func(m *models.WorkspaceMember) {
		m.Role = models.RoleAdmin
	})

	for _, tc := range []struct {
		name   string
		member models.WorkspaceMember
		want   bool
	}{
		{"dismissed_admin", dismissedAdmin, false},
		{"eligible_admin", eligibleAdmin, true},
		{"ineligible_admin", ineligibleAdmin, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				got, err := partnerinvite.Show(ctx, tc.member)
				if err != nil {
					b.Fatal(err)
				}
				if got != tc.want {
					b.Fatalf("Show() = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
