package clients_test

import (
	"slices"
	"testing"
	"time"

	"app/clients"
	"app/database/factories"
	"app/models"
	"app/tests"
)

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
