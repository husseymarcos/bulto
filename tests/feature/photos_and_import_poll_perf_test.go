package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func extractInertiaPageJSON(t *testing.T, html string) []byte {
	t.Helper()
	_, rest, ok := strings.Cut(html, `type="application/json">`)
	if !ok {
		t.Fatalf("could not find inertia page payload in HTML")
	}
	encoded, _, ok := strings.Cut(rest, "</script>")
	if !ok {
		t.Fatalf("could not find closing script tag for inertia page payload")
	}
	return []byte(encoded)
}

func TestAdminPhotosPayloadOmitsName(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))

	// Insert 500 products with realistic names, inserting a "ZZZ" name before
	// an "AAA" name so we also verify ORDER BY name, id remains deterministic.
	const total = 500
	rows := make([]db.Values, 0, total)
	rows = append(rows, db.Values{
		"workspace_id": workspace.ID,
		"sku":          "SKU-LAST",
		"name":         "ZZZ Termo acero inoxidable 1 L edición mayorista",
		"active":       true,
	})
	rows = append(rows, db.Values{
		"workspace_id": workspace.ID,
		"sku":          "SKU-FIRST",
		"name":         "AAA Mate imperial calabaza cincelado a mano",
		"active":       true,
	})
	for i := 2; i < total; i++ {
		rows = append(rows, db.Values{
			"workspace_id": workspace.ID,
			"sku":          fmt.Sprintf("SKU-%04d", i),
			"name":         fmt.Sprintf("Producto mayorista de ejemplo número %04d", i),
			"active":       true,
		})
	}
	if err := db.Table("products").Insert(client.Context(), rows...); err != nil {
		t.Fatalf("insert 500 products: %v", err)
	}

	resp := client.ActingAs(adminMember.User).
		Get(fmt.Sprintf("/admin/%d/photos", workspace.ID)).
		AssertInertia("Admin/Photos")

	rawPage := extractInertiaPageJSON(t, resp.Body)
	var page struct {
		Props map[string]json.RawMessage `json:"props"`
	}
	if err := json.Unmarshal(rawPage, &page); err != nil {
		t.Fatalf("unmarshal inertia page: %v", err)
	}

	productsRaw := page.Props["products"]
	t.Logf("Admin/Photos 500 products: products_prop_bytes=%d full_page_json_bytes=%d",
		len(productsRaw), len(rawPage))

	var products []map[string]any
	if err := json.Unmarshal(productsRaw, &products); err != nil {
		t.Fatalf("unmarshal products prop: %v", err)
	}
	if len(products) != total {
		t.Fatalf("got %d products, want %d", len(products), total)
	}
	if got := products[0]["sku"]; got != "SKU-FIRST" {
		t.Errorf("products[0].sku = %v, want SKU-FIRST (ORDER BY name, id must stay deterministic)", got)
	}
	if got := products[len(products)-1]["sku"]; got != "SKU-LAST" {
		t.Errorf("products[last].sku = %v, want SKU-LAST", got)
	}
	for i, item := range products {
		if _, hasName := item["name"]; hasName {
			t.Fatalf("products[%d] unexpectedly includes unused 'name' field: %v", i, item)
		}
		if _, hasID := item["id"]; !hasID {
			t.Fatalf("products[%d] missing 'id' field", i)
		}
		if _, hasSKU := item["sku"]; !hasSKU {
			t.Fatalf("products[%d] missing 'sku' field", i)
		}
		if _, hasPhoto := item["has_photo"]; !hasPhoto {
			t.Fatalf("products[%d] missing 'has_photo' field", i)
		}
	}
}

func TestAdminImportsPartialReloadSkipsPriceLists(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client.Create(factories.PriceList.Recycle(workspace))
	storeImport(t, client, workspace, models.ImportRunning, 0)

	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	importsURL := fmt.Sprintf("/admin/%d/imports", workspace.ID)

	// Full render evaluates lists and imports.
	startCapture()
	fullResp := authed.Get(importsURL).AssertInertia("Admin/Import")
	fullQueries := stopCapture()
	t.Logf("Full GET /imports: total=%d price_lists=%d catalog_imports=%d",
		len(fullQueries),
		countTableSelects(fullQueries, "price_lists"),
		countTableSelects(fullQueries, "catalog_imports"))
	if got := countTableSelects(fullQueries, "price_lists"); got != 1 {
		t.Errorf("full GET /imports queried price_lists %d times, want 1\nqueries:\n%s",
			got, strings.Join(fullQueries, "\n"))
	}

	var page struct {
		Version string                     `json:"version"`
		Props   map[string]json.RawMessage `json:"props"`
	}
	if err := json.Unmarshal(extractInertiaPageJSON(t, fullResp.Body), &page); err != nil {
		t.Fatalf("unmarshal full page: %v", err)
	}
	if _, ok := page.Props["lists"]; !ok {
		t.Fatalf("full render missing lists prop")
	}

	// Partial reload matching Admin/Import.tsx: usePoll(1500, { only: ['imports', 'status'] }).
	startCapture()
	partialBody := authed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		WithHeader("X-Inertia-Partial-Component", "Admin/Import").
		WithHeader("X-Inertia-Partial-Data", "imports,status").
		Get(importsURL).AssertOK().Body
	partialQueries := stopCapture()
	t.Logf("Partial GET /imports (imports,status): total=%d price_lists=%d catalog_imports=%d",
		len(partialQueries),
		countTableSelects(partialQueries, "price_lists"),
		countTableSelects(partialQueries, "catalog_imports"))

	var partialPage struct {
		Props map[string]json.RawMessage `json:"props"`
	}
	if err := json.Unmarshal([]byte(partialBody), &partialPage); err != nil {
		t.Fatalf("unmarshal partial page: %v", err)
	}
	if _, ok := partialPage.Props["imports"]; !ok {
		t.Fatalf("partial reload missing imports prop")
	}
	if _, ok := partialPage.Props["lists"]; ok {
		t.Errorf("partial reload unexpectedly included lists prop")
	}
	if got := countTableSelects(partialQueries, "price_lists"); got != 0 {
		t.Errorf("partial reload (imports,status) queried price_lists %d times, want 0\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}
}

// Pages ship at most 200 of an import's errors; failed_rows keeps the
// true count.
func TestAdminImportShipsAtMost200Errors(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	storeImportWithManyErrors(t, client, workspace, 250)

	client.ActingAs(adminMember.User).
		Get(fmt.Sprintf("/admin/%d/imports", workspace.ID)).
		AssertInertia("Admin/Import").
		AssertProp("imports.data.0.failed_rows", 250).
		AssertPropMissing("imports.data.0.errors.200").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("imports.data.0.errors", 200)
		})
}

func TestOnboardingProductPartialReloadSkipsProductAndCurrency(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client.Create(factories.PriceList.Recycle(workspace))
	storeImport(t, client, workspace, models.ImportRunning, 0)

	authed := client.ActingAs(adminMember.User).WithoutRedirects()
	const productURL = "/bienvenida/producto"

	// Full render evaluates product, currency, and import.
	startCapture()
	fullResp := authed.Get(productURL).AssertInertia("Onboarding/Product")
	fullQueries := stopCapture()
	t.Logf("Full GET /bienvenida/producto: total=%d products=%d price_lists=%d catalog_imports=%d",
		len(fullQueries),
		countTableSelects(fullQueries, "products"),
		countTableSelects(fullQueries, "price_lists"),
		countTableSelects(fullQueries, "catalog_imports"))

	var page struct {
		Version string                     `json:"version"`
		Props   map[string]json.RawMessage `json:"props"`
	}
	if err := json.Unmarshal(extractInertiaPageJSON(t, fullResp.Body), &page); err != nil {
		t.Fatalf("unmarshal full page: %v", err)
	}
	for _, want := range []string{"product", "currency", "import"} {
		if _, ok := page.Props[want]; !ok {
			t.Fatalf("full render missing %q prop", want)
		}
	}

	// Partial reload matching OnboardingImport.tsx: usePoll(1500, { only: ['import'] }).
	startCapture()
	partialBody := authed.
		WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		WithHeader("X-Inertia-Partial-Component", "Onboarding/Product").
		WithHeader("X-Inertia-Partial-Data", "import").
		Get(productURL).AssertOK().Body
	partialQueries := stopCapture()
	t.Logf("Partial GET /bienvenida/producto (import): total=%d products=%d price_lists=%d catalog_imports=%d",
		len(partialQueries),
		countTableSelects(partialQueries, "products"),
		countTableSelects(partialQueries, "price_lists"),
		countTableSelects(partialQueries, "catalog_imports"))

	var partialPage struct {
		Props map[string]json.RawMessage `json:"props"`
	}
	if err := json.Unmarshal([]byte(partialBody), &partialPage); err != nil {
		t.Fatalf("unmarshal partial page: %v", err)
	}
	if _, ok := partialPage.Props["import"]; !ok {
		t.Fatalf("partial reload missing import prop")
	}
	for _, omitted := range []string{"product", "currency"} {
		if _, ok := partialPage.Props[omitted]; ok {
			t.Errorf("partial reload unexpectedly included %q prop", omitted)
		}
	}
	if got := countTableSelects(partialQueries, "products"); got != 0 {
		t.Errorf("partial reload (import) queried products %d times, want 0\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}
	if got := countTableSelects(partialQueries, "price_lists"); got != 0 {
		t.Errorf("partial reload (import) queried price_lists %d times, want 0\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}
	if got := countTableSelects(partialQueries, "catalog_imports"); got != 1 {
		t.Errorf("partial reload (import) queried catalog_imports %d times, want 1\nqueries:\n%s",
			got, strings.Join(partialQueries, "\n"))
	}
}
