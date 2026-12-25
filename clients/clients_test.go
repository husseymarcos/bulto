package clients_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/db"

	"app/clients"
	"app/database/factories"
	"app/models"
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

func TestListGroupsQuotesByWhoSentThem(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := func(label *string) models.CatalogLink {
		return client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list),
			func(l *models.CatalogLink) { l.ClientLabel = label })
	}
	plain, labeled := link(nil), link(new("Kiosco Sur"))
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	day := 0
	quote := func(l models.CatalogLink, name, phone string, currency models.Currency, cents int64) {
		client.Create(factories.QuoteRequest.For("catalog_link", l), func(q *models.QuoteRequest) {
			q.BuyerName, q.BuyerPhone, q.Currency, q.TotalCents = name, phone, currency, cents
			q.CreatedAt = start.AddDate(0, 0, day)
		})
		day++
	}

	quote(plain, "Marta", "5491155550142", models.USD, 700)
	quote(plain, "José Paz", "", models.ARS, 1000)
	quote(labeled, "", "", models.ARS, 50)
	quote(plain, "", "", models.ARS, 99) // names nobody
	quote(plain, "JOSÉ  paz", "", models.ARS, 0)
	quote(plain, "Marta Ruiz", "5491155550142", models.ARS, 300)
	quote(plain, "", "5491155550142", models.ARS, 200)
	other := client.Create(factories.Workspace)
	quote(client.Create(factories.CatalogLink.Recycle(other).
		Recycle(client.Create(factories.WorkspaceMember.Recycle(other))).
		Recycle(client.Create(factories.PriceList.Recycle(other)))), "Ajeno", "", models.ARS, 1)

	got, err := clients.List(client.Context(), workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []clients.Client{
		{Name: "Marta Ruiz", PhoneDisplay: "+54 9 11 5555 0142", WhatsAppURL: "https://wa.me/5491155550142", Orders: 3,
			LastOrderAt: start.AddDate(0, 0, 6), Totals: []clients.Total{{models.ARS, 500}, {models.USD, 700}}},
		{Name: "JOSÉ  paz", Orders: 2, LastOrderAt: start.AddDate(0, 0, 4), Totals: []clients.Total{{models.ARS, 1000}}, Unpriced: 1},
		{Name: "Kiosco Sur", Orders: 1, LastOrderAt: start.AddDate(0, 0, 2), Totals: []clients.Total{{models.ARS, 50}}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d clients, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.Name || g.PhoneDisplay != w.PhoneDisplay || g.WhatsAppURL != w.WhatsAppURL ||
			g.Orders != w.Orders || g.Unpriced != w.Unpriced ||
			!g.LastOrderAt.Equal(w.LastOrderAt) || !slices.Equal(g.Totals, w.Totals) {
			t.Errorf("client %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestListUsesSingleQuery(t *testing.T) {
	recorder := &queryRecorder{}
	client := tests.New(t, recorder)
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := func(label *string) models.CatalogLink {
		return client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list),
			func(l *models.CatalogLink) { l.ClientLabel = label })
	}

	// Links with zero quotes (labeled and unlabeled) must never be emitted.
	_ = link(new("Sin Pedidos"))
	_ = link(nil)

	t.Run("empty workspace with zero-quote links", func(t *testing.T) {
		var got []clients.Client
		var err error
		queries := recorder.record(func() {
			got, err = clients.List(client.Context(), workspace.ID)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(queries) != 1 {
			t.Fatalf("got %d queries, want 1:\n%v", len(queries), queries)
		}
		if len(got) != 0 {
			t.Fatalf("got %d clients, want 0: %+v", len(got), got)
		}
	})

	plain := link(nil)
	labeled := link(new("Kiosco Norte"))
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	day := 0
	quote := func(l models.CatalogLink, name, phone string, currency models.Currency, cents int64) {
		client.Create(factories.QuoteRequest.For("catalog_link", l), func(q *models.QuoteRequest) {
			q.BuyerName, q.BuyerPhone, q.Currency, q.TotalCents = name, phone, currency, cents
			q.CreatedAt = start.AddDate(0, 0, day)
		})
		day++
	}

	// Labeled link: blank name falls back to label; multiple quotes aggregate.
	quote(labeled, "", "", models.ARS, 150)
	quote(labeled, "", "", models.ARS, 250)
	// Labeled link: explicit buyer name overrides label.
	quote(labeled, "Lucia", "", models.USD, 400)
	// Unlabeled link: multiple quotes merge by phone; anonymous quote skipped.
	quote(plain, "", "", models.ARS, 999)
	quote(plain, "Diego", "5491144440100", models.ARS, 100)
	quote(plain, "Diego M.", "5491144440100", models.ARS, 0)

	t.Run("populated workspace", func(t *testing.T) {
		var got []clients.Client
		var err error
		queries := recorder.record(func() {
			got, err = clients.List(client.Context(), workspace.ID)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(queries) != 1 {
			t.Fatalf("got %d queries, want 1:\n%v", len(queries), queries)
		}
		want := []clients.Client{
			{
				Name: "Diego M.", PhoneDisplay: "+54 9 11 4444 0100", WhatsAppURL: "https://wa.me/5491144440100",
				Orders: 2, Unpriced: 1, LastOrderAt: start.AddDate(0, 0, 5),
				Totals: []clients.Total{{Currency: models.ARS, Cents: 100}},
			},
			{
				Name: "Lucia", Orders: 1, LastOrderAt: start.AddDate(0, 0, 2),
				Totals: []clients.Total{{Currency: models.USD, Cents: 400}},
			},
			{
				Name: "Kiosco Norte", Orders: 2, LastOrderAt: start.AddDate(0, 0, 1),
				Totals: []clients.Total{{Currency: models.ARS, Cents: 400}},
			},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d clients, want %d: %+v", len(got), len(want), got)
		}
		for i, w := range want {
			g := got[i]
			if g.Name != w.Name || g.PhoneDisplay != w.PhoneDisplay || g.WhatsAppURL != w.WhatsAppURL ||
				g.Orders != w.Orders || g.Unpriced != w.Unpriced ||
				!g.LastOrderAt.Equal(w.LastOrderAt) || !slices.Equal(g.Totals, w.Totals) {
				t.Errorf("client %d = %+v, want %+v", i, g, w)
			}
		}
	})
}

func BenchmarkList(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))

	links := make([]models.CatalogLink, 50)
	for i := range links {
		var label *string
		if i%2 == 0 {
			label = new(fmt.Sprintf("Cliente %02d", i))
		}
		links[i] = client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list),
			func(l *models.CatalogLink) { l.ClientLabel = label })
	}
	// Extra labeled links with zero quotes to reflect workspaces with many share links.
	for i := range 100 {
		label := fmt.Sprintf("Unused %03d", i)
		client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list),
			func(l *models.CatalogLink) { l.ClientLabel = &label })
	}

	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for n := range 600 {
		l := links[n%len(links)]
		client.Create(factories.QuoteRequest.For("catalog_link", l), func(q *models.QuoteRequest) {
			if n%3 == 0 {
				q.BuyerName = ""
				q.BuyerPhone = fmt.Sprintf("549115555%04d", n%40)
			} else if n%3 == 1 {
				q.BuyerName = fmt.Sprintf("Buyer %02d", n%30)
				q.BuyerPhone = ""
			} else {
				q.BuyerName = ""
				q.BuyerPhone = ""
			}
			if n%4 == 0 {
				q.Currency = models.USD
			} else {
				q.Currency = models.ARS
			}
			q.TotalCents = int64((n % 5) * 100)
			q.CreatedAt = start.Add(time.Duration(n) * time.Minute)
		})
	}

	ctx := client.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := clients.List(ctx, workspace.ID); err != nil {
			b.Fatal(err)
		}
	}
}
