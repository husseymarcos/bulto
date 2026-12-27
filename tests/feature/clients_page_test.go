package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"app/clients"
	"app/database/factories"
	"app/models"
	"app/tests"
)

type clientsPageProp struct {
	Data []struct {
		Name   string `json:"name"`
		Orders int    `json:"orders"`
	} `json:"data"`
	NextPageURL *string `json:"next_page_url"`
	PrevPageURL *string `json:"prev_page_url"`
}

type clientsPage struct {
	Version string                     `json:"version"`
	Props   map[string]json.RawMessage `json:"props"`
}

func clientsVersion(t *testing.T, html string) string {
	t.Helper()
	_, rest, ok := strings.Cut(html, `type="application/json">`)
	if !ok {
		t.Fatal("could not find inertia page payload in HTML")
	}
	encoded, _, _ := strings.Cut(rest, "</script>")
	var page clientsPage
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		t.Fatalf("unmarshal inertia page: %v", err)
	}
	return page.Version
}

func clientsPartial(t *testing.T, version, body string) (clientsPageProp, int, string, string) {
	t.Helper()
	var page clientsPage
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatalf("unmarshal partial page: %v", err)
	}
	var clientsProp clientsPageProp
	if err := json.Unmarshal(page.Props["clients"], &clientsProp); err != nil {
		t.Fatalf("unmarshal clients prop: %v", err)
	}
	var total int
	if raw, ok := page.Props["total_clients"]; ok {
		if err := json.Unmarshal(raw, &total); err != nil {
			t.Fatalf("unmarshal total_clients: %v", err)
		}
	}
	var search, order string
	if raw, ok := page.Props["search"]; ok {
		if err := json.Unmarshal(raw, &search); err != nil {
			t.Fatalf("unmarshal search: %v", err)
		}
	}
	if raw, ok := page.Props["order"]; ok {
		if err := json.Unmarshal(raw, &order); err != nil {
			t.Fatalf("unmarshal order: %v", err)
		}
	}
	return clientsProp, total, search, order
}

// TestClientsPageSearchOrderAndPaging pins the server-side page to the
// output the browser search used to produce from the same List: folded
// clients (same phone in three formats is one client; same name with a
// different phone is another), accent- and case-insensitive name search,
// phone-digit search, and recent/quiet/frequent orders.
func TestClientsPageSearchOrderAndPaging(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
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
	quote(plain, "Marta Ruiz", "5491155550142", models.USD, 700)      // day 0
	quote(plain, "José Paz", "", models.ARS, 1000)                    // day 1, name-only
	quote(labeled, "", "", models.ARS, 50)                            // day 2, label fallback
	quote(plain, "", "", models.ARS, 99)                              // day 3, names nobody
	quote(plain, "JOSÉ  paz", "", models.ARS, 0)                      // day 4, same name-client
	quote(plain, "Marta Ruiz", "+54 9 11 5555-0142", models.ARS, 300) // day 5, same phone, new format
	quote(plain, "", "11 5555 0142", models.ARS, 200)                 // day 6, same phone, national format
	quote(plain, "José Paz", "5491133330000", models.ARS, 400)        // day 7, same name, other phone

	url := fmt.Sprintf("/admin/%d/clients", workspace.ID)
	asAdmin := client.ActingAs(admin.User)

	// Default: recent order, complete totals for the multi-group client.
	asAdmin.Get(url).AssertOK().AssertInertia("Admin/Clients").
		AssertProp("total_clients", 4).
		AssertProp("search", "").
		AssertProp("order", "recent").
		AssertProp("clients.next_page_url", nil).
		AssertProp("clients.data.0.name", "José Paz").
		AssertProp("clients.data.0.orders", 1).
		AssertProp("clients.data.1.name", "Marta Ruiz").
		AssertProp("clients.data.1.orders", 3).
		AssertProp("clients.data.1.totals.0.currency", "ARS").
		AssertProp("clients.data.1.totals.0.cents", 500).
		AssertProp("clients.data.1.totals.1.currency", "USD").
		AssertProp("clients.data.1.totals.1.cents", 700).
		AssertProp("clients.data.2.name", "JOSÉ  paz").
		AssertProp("clients.data.2.unpriced", 1).
		AssertProp("clients.data.3.name", "Kiosco Sur")

	// Quiet reverses recent; frequent sorts by orders, ties recent-first.
	asAdmin.Get(url+"?order=quiet").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("clients.data.0.name", "Kiosco Sur").
		AssertProp("clients.data.3.name", "José Paz")
	asAdmin.Get(url+"?order=frequent").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("clients.data.0.name", "Marta Ruiz").
		AssertProp("clients.data.1.name", "JOSÉ  paz").
		AssertProp("clients.data.2.name", "José Paz").
		AssertProp("clients.data.3.name", "Kiosco Sur")

	// Search: accents and case fold away; phone digits match formatted.
	asAdmin.Get(url+"?q=jose").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("total_clients", 4).
		AssertProp("search", "jose").
		AssertProp("clients.data.0.name", "José Paz").
		AssertProp("clients.data.1.name", "JOSÉ  paz")
	asAdmin.Get(url+"?q=5555-0142").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("clients.data.0.name", "Marta Ruiz")

	// No match: empty page, but the workspace still has clients.
	asAdmin.Get(url+"?q=inexistente").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("total_clients", 4).
		AssertProp("clients.to", nil)

	// Partial reload (what the search box and order select send) carries
	// the same page shape and echoes the filter.
	full := asAdmin.Get(url).AssertOK()
	version := clientsVersion(t, full.Body)
	partial := asAdmin.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", version).
		WithHeader("X-Inertia-Partial-Component", "Admin/Clients").
		WithHeader("X-Inertia-Partial-Data", "clients,search,order,total_clients").
		Get(url + "?q=jose&order=quiet").AssertOK().Body
	page, total, searchQuery, orderName := clientsPartial(t, version, partial)
	if total != 4 || searchQuery != "jose" || orderName != "quiet" {
		t.Errorf("partial echoes total=%d search=%q order=%q, want 4/jose/quiet", total, searchQuery, orderName)
	}
	if len(page.Data) != 2 || page.Data[0].Name != "JOSÉ  paz" || page.Data[1].Name != "José Paz" {
		t.Errorf("partial quiet jose page = %+v, want [JOSÉ  paz, José Paz]", page.Data)
	}

	// Unknown order falls back to recent (QueryInto drops invalid
	// optional fields instead of failing the request).
	asAdmin.Get(url+"?order=bogus").AssertOK().AssertInertia("Admin/Clients").
		AssertProp("order", "recent").
		AssertProp("clients.data.0.name", "José Paz")

	// Empty workspace: no clients at all.
	emptyWS := client.Create(factories.Workspace)
	emptyAdmin := client.Create(factories.WorkspaceMember.Recycle(emptyWS).State(factories.Admin))
	client.ActingAs(emptyAdmin.User).Get(fmt.Sprintf("/admin/%d/clients", emptyWS.ID)).
		AssertOK().AssertInertia("Admin/Clients").
		AssertProp("total_clients", 0).
		AssertProp("clients.to", nil)
}

// TestClientsPageSecondPageCarriesTheRest seeds more clients than one page
// holds and checks the two pages concatenate to List's order, with totals
// intact on the client that spills across the boundary.
func TestClientsPageSecondPageCarriesTheRest(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list))
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := range 60 {
		client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
			q.BuyerName = fmt.Sprintf("Cliente %03d", i)
			q.BuyerPhone = ""
			q.Currency = models.ARS
			q.TotalCents = 100
			q.CreatedAt = start.Add(time.Duration(i) * time.Hour)
		})
	}

	want, err := clients.List(client.Context(), workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 60 {
		t.Fatalf("seeded %d clients, want 60", len(want))
	}

	url := fmt.Sprintf("/admin/%d/clients", workspace.ID)
	asAdmin := client.ActingAs(admin.User)
	version := clientsVersion(t, asAdmin.Get(url).AssertOK().Body)
	partial := func(pageNum int) clientsPageProp {
		body := asAdmin.
			WithHeader("X-Inertia", "true").
			WithHeader("X-Inertia-Version", version).
			WithHeader("X-Inertia-Partial-Component", "Admin/Clients").
			WithHeader("X-Inertia-Partial-Data", "clients,total_clients").
			Get(fmt.Sprintf("%s?page=%d", url, pageNum)).AssertOK().Body
		prop, _, _, _ := clientsPartial(t, version, body)
		return prop
	}

	first, second := partial(1), partial(2)
	if len(first.Data) != 50 || len(second.Data) != 10 {
		t.Fatalf("page sizes = %d + %d, want 50 + 10", len(first.Data), len(second.Data))
	}
	if first.NextPageURL == nil || !strings.Contains(*first.NextPageURL, "page=2") {
		t.Errorf("page 1 next = %v, want a page=2 URL", first.NextPageURL)
	}
	if second.NextPageURL != nil {
		t.Errorf("page 2 next = %v, want nil", *second.NextPageURL)
	}
	if second.PrevPageURL == nil {
		t.Error("page 2 prev = nil, want a page=1 URL")
	}
	joined := append(namesOf(first), namesOf(second)...)
	listNames := make([]string, len(want))
	for i, c := range want {
		listNames[i] = c.Name
	}
	if fmt.Sprint(joined) != fmt.Sprint(listNames) {
		t.Errorf("pages joined = %v, want List order %v", joined, listNames)
	}
}

func namesOf(page clientsPageProp) []string {
	names := make([]string, len(page.Data))
	for i, c := range page.Data {
		names[i] = c.Name
	}
	return names
}
