package quoteinbox_test

import (
	"slices"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/pagination"

	"app/database/factories"
	"app/models"
	"app/quoteinbox"
	"app/tests"
)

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
