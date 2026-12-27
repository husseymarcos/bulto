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
	"go.laravel.com/model"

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

// BenchmarkList seeds 100k quotes folding to 10k clients over 50 links
// (10 quotes per client, the same phone typed three ways, two currencies).
// List is the unchanged fold; ListAndFirstPage adds the page's search and
// slice, which must cost about the same — the win is the wire, not the fold.
func BenchmarkList(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))

	links := make([]models.CatalogLink, 50)
	for i := range links {
		links[i] = client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list))
	}

	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		batch := make([]models.QuoteRequest, 0, 500)
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			if err := model.InsertMany(txCtx, batch); err != nil {
				return err
			}
			batch = batch[:0]
			return nil
		}
		for n := range 100_000 {
			ci, seq := n/10, n%10
			national := fmt.Sprintf("11%08d", ci)
			var phone string
			switch seq % 3 {
			case 0:
				phone = "549" + national
			case 1:
				phone = "+54 9 11 " + national[2:6] + "-" + national[6:]
			default:
				phone = "11 " + national[2:6] + " " + national[6:]
			}
			currency := models.ARS
			if seq == 0 {
				currency = models.USD
			}
			cents := int64((seq + 1) * 100)
			if seq%5 == 4 {
				cents = 0
			}
			at := start.Add(time.Duration(n) * time.Minute)
			q := models.QuoteRequest{
				WorkspaceID:   workspace.ID,
				CatalogLinkID: links[ci%len(links)].ID,
				RepMemberID:   member.ID,
				BuyerName:     fmt.Sprintf("Buyer %d", ci),
				BuyerPhone:    phone,
				Currency:      currency,
				TotalCents:    cents,
				Status:        models.QuoteNew,
				CreatedAt:     at,
				UpdatedAt:     at,
			}
			q.Items.V = []models.QuoteItem{}
			batch = append(batch, q)
			if len(batch) >= 500 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		return flush()
	})
	if err != nil {
		b.Fatal(err)
	}

	all, err := clients.List(ctx, workspace.ID)
	if err != nil {
		b.Fatal(err)
	}
	if len(all) != 10_000 {
		b.Fatalf("seeded %d clients, want 10000", len(all))
	}

	b.ReportAllocs()
	b.Run("List", func(b *testing.B) {
		for b.Loop() {
			if _, err := clients.List(ctx, workspace.ID); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ListAndFirstPage", func(b *testing.B) {
		for b.Loop() {
			all, err := clients.List(ctx, workspace.ID)
			if err != nil {
				b.Fatal(err)
			}
			page := clients.SearchClients(all, "buyer 999", clients.OrderFrequent)
			_ = page[:min(50, len(page))]
		}
	})
}
