package clients_test

import (
	"slices"
	"testing"

	"app/clients"
)

// These cases mirror the browser search the page used to run
// (resources/js/pages/Admin/clientSearch.ts, covered by adminSearch.test.ts
// until the search moved server-side): same fixtures, same expectations.
func TestSearchClientsMatchesBrowserSearch(t *testing.T) {
	list := []clients.Client{
		{Key: "1", Name: "Ferretería San Martín", PhoneDisplay: "+54 9 11 4555-0101", Orders: 3},
		{Key: "2", Name: "Corralón Ñandú", PhoneDisplay: "+54 9 351 600-2200", Orders: 12},
		{Key: "3", Name: "Pinturería Norte", PhoneDisplay: "+54 9 11 4999-8877", Orders: 7},
	}
	keys := func(got []clients.Client) []string {
		out := make([]string, len(got))
		for i, c := range got {
			out[i] = c.Key
		}
		return out
	}
	cases := []struct {
		query string
		order clients.Order
		want  []string
	}{
		{"", clients.OrderRecent, []string{"1", "2", "3"}},
		{"", clients.OrderQuiet, []string{"3", "2", "1"}},
		{"", clients.OrderFrequent, []string{"2", "3", "1"}},
		{"ferreteria", clients.OrderRecent, []string{"1"}},
		{"FERRETERÍA", clients.OrderRecent, []string{"1"}},
		{"  ferreteria  ", clients.OrderRecent, []string{"1"}},
		{"nandu", clients.OrderRecent, []string{"2"}},
		{"ÑANDÚ", clients.OrderRecent, []string{"2"}},
		{"351-600", clients.OrderRecent, []string{"2"}},
		{"+54 9 11", clients.OrderRecent, []string{"1", "3"}},
		{"(351) 600", clients.OrderRecent, []string{"2"}},
		{"inexistente", clients.OrderRecent, []string{}},
		{"+", clients.OrderRecent, []string{}},
		{"san martin", clients.OrderFrequent, []string{"1"}},
	}
	for _, tc := range cases {
		got := keys(clients.SearchClients(list, tc.query, tc.order))
		if !slices.Equal(got, tc.want) {
			t.Errorf("SearchClients(%q, %s) = %v, want %v", tc.query, tc.order, got, tc.want)
		}
	}
	// Quiet and frequent must not reorder the caller's list.
	wantList := []string{"1", "2", "3"}
	if got := keys(list); !slices.Equal(got, wantList) {
		t.Errorf("SearchClients mutated its input: %v, want %v", got, wantList)
	}
}

func TestSearchClientsFoldsLikeTheBrowserNormalize(t *testing.T) {
	list := []clients.Client{
		{Key: "1", Name: "Straße × Hnos", Orders: 1},
		{Key: "2", Name: "Jose\u0301 Paz", Orders: 1}, // decomposed é
		{Key: "3", Name: "Caja — Grande", Orders: 1},
	}
	cases := []struct {
		query string
		want  []string
	}{
		{"strasse", []string{"1"}},
		{"straße", []string{"1"}},
		{"x hnos", []string{"1"}},
		{"jose paz", []string{"2"}},
		{"josé", []string{"2"}},
		{"caja - grande", []string{"3"}},
	}
	for _, tc := range cases {
		got := clients.SearchClients(list, tc.query, clients.OrderRecent)
		keys := make([]string, len(got))
		for i, c := range got {
			keys[i] = c.Key
		}
		if !slices.Equal(keys, tc.want) {
			t.Errorf("SearchClients(%q) = %v, want %v", tc.query, keys, tc.want)
		}
	}
}

func TestSearchClientsFrequentKeepsListOrderOnTies(t *testing.T) {
	list := []clients.Client{
		{Key: "a", Orders: 2},
		{Key: "b", Orders: 5},
		{Key: "c", Orders: 2},
		{Key: "d", Orders: 5},
	}
	got := clients.SearchClients(list, "", clients.OrderFrequent)
	want := []string{"b", "d", "a", "c"}
	keys := make([]string, len(got))
	for i, c := range got {
		keys[i] = c.Key
	}
	if !slices.Equal(keys, want) {
		t.Errorf("frequent = %v, want %v", keys, want)
	}
}
