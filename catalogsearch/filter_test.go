package catalogsearch_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/catalogsearch"
	"app/database/factories"
	"app/models"
	"app/tests"
)

type seedProduct struct {
	SKU         string
	Name        string
	Category    *string
	Description *string
	Active      bool
}

func seedProducts(t *testing.T, ctx context.Context, ws models.Workspace, products []seedProduct) {
	t.Helper()
	now := time.Now().UTC()
	seen := map[string]bool{}
	for i, p := range products {
		if p.Category == nil || seen[*p.Category] {
			continue
		}
		seen[*p.Category] = true
		slug := fmt.Sprintf("cat-%d", i)
		if _, err := db.Exec(ctx, "insert into categories (workspace_id, name, slug, sort_order, created_at, updated_at) values (?,?,?,?,?,?)", ws.ID, *p.Category, slug, int64(i), now, now); err != nil {
			t.Fatal(err)
		}
	}
	categories, err := model.Query[models.Category]().WhereEq("workspace_id", ws.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	categoryIDs := map[string]int64{}
	for _, c := range categories {
		categoryIDs[c.Name] = c.ID
	}
	args := []any{}
	var sb strings.Builder
	sb.WriteString("insert into products (workspace_id, category_id, sku, name, description, stock_status, active, sort_order, created_at, updated_at) values ")
	for i, p := range products {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString("(?,?,?,?,?,?,?,?,?,?)")
		var categoryID any
		if p.Category != nil {
			categoryID = categoryIDs[*p.Category]
		}
		var desc any
		if p.Description != nil {
			desc = *p.Description
		}
		args = append(args, ws.ID, categoryID, p.SKU, p.Name, desc, string(models.InStock), p.Active, int64(i), now, now)
	}
	if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
		t.Fatal(err)
	}
}

func searchSKUs(t *testing.T, ctx context.Context, wsID int64, query string) ([]int64, []string) {
	t.Helper()
	scoped := model.Query[models.Product]().WhereEq("workspace_id", wsID)
	filtered, err := catalogsearch.Filter(ctx, scoped, wsID, query)
	if err != nil {
		t.Fatal(err)
	}
	found, err := filtered.OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(found))
	skus := make([]string, 0, len(found))
	for _, p := range found {
		ids = append(ids, p.ID)
		skus = append(skus, p.SKU)
	}
	return ids, skus
}

// Filter over the database must land on the same finds as the in-memory
// matches in TestSearchExamples, for every search in testdata/examples.json.
func TestFilterExamples(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	data, err := os.ReadFile("testdata/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples struct {
		Products []struct {
			SKU         string  `json:"sku"`
			Name        string  `json:"name"`
			Category    *string `json:"category"`
			Description *string `json:"description"`
		}
		Searches []struct {
			Query string
			Finds []string
		}
	}
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	seed := make([]seedProduct, 0, len(examples.Products))
	for _, p := range examples.Products {
		seed = append(seed, seedProduct{SKU: p.SKU, Name: p.Name, Category: p.Category, Description: p.Description, Active: true})
	}

	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	seedProducts(t, ctx, wsA, seed)
	seedProducts(t, ctx, wsB, seed)

	idsB, _ := searchSKUs(t, ctx, wsB.ID, "dmx consola")
	for _, search := range examples.Searches {
		_, found := searchSKUs(t, ctx, wsA.ID, search.Query)
		want := search.Finds
		if want == nil {
			want = []string{}
		}
		if !slices.Equal(found, want) {
			t.Errorf("Filter %q finds %v, want %v", search.Query, found, want)
		}
	}
	// The twin workspace holds the same SKUs: a leak would show here.
	_, foundB := searchSKUs(t, ctx, wsB.ID, "dmx consola")
	if !slices.Equal(foundB, []string{"CAB-01", "CON-192"}) {
		t.Errorf("workspace B finds %v, want [CAB-01 CON-192]", foundB)
	}
	if len(idsB) != 2 {
		t.Errorf("workspace B returned %d ids, want 2", len(idsB))
	}
}

func TestFilterEdgeCases(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	strptr := func(s string) *string { return &s }
	seedProducts(t, ctx, ws, []seedProduct{
		{SKU: "TRAP-1", Name: "Cable [x] ^test- *star* ?q", Active: true},
		{SKU: "EMO-1", Name: "Cable 😀 especial", Active: true},
		{SKU: "STR-1", Name: "Straße", Active: true},
		{SKU: "INA-1", Name: "Inactivo unico", Active: false},
		{SKU: "HALF-1", Name: "Half-Wired plug", Active: true},
		{SKU: "GUI-1", Name: "Guía – rápida", Category: strptr("Manuales"), Active: true},
	})
	other := client.Create(factories.Workspace)

	cases := []struct {
		query string
		want  []string
	}{
		{"[", []string{"TRAP-1"}},
		{"]", []string{"TRAP-1"}},
		{"^test", []string{"TRAP-1"}},
		{"*", []string{"TRAP-1"}},
		{"?", []string{"TRAP-1"}},
		{"cable", []string{"TRAP-1", "EMO-1"}},
		{"especial", []string{"EMO-1"}},
		{"strasse", []string{"STR-1"}},
		{"inactivo", []string{"INA-1"}},
		{"half-wired", []string{"HALF-1"}},
		{"guia rapida", []string{"GUI-1"}},
		{"", []string{"TRAP-1", "EMO-1", "STR-1", "INA-1", "HALF-1", "GUI-1"}},
	}
	for _, tc := range cases {
		_, found := searchSKUs(t, ctx, ws.ID, tc.query)
		if !slices.Equal(found, tc.want) {
			t.Errorf("Filter %q finds %v, want %v", tc.query, found, tc.want)
		}
	}
	if _, found := searchSKUs(t, ctx, other.ID, "cable"); len(found) != 0 {
		t.Errorf("empty workspace finds %v, want none", found)
	}
}
