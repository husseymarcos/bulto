package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestNewAdminsSetUpTheirCatalogInTheWizard(t *testing.T) {
	client, workspace := onboardingSetup(t)
	ctx := client.Context()
	dashboard := fmt.Sprintf("/admin/%d", workspace.ID)

	client.Get("/admin").AssertRedirect("/bienvenida/empresa")
	client.Get("/bienvenida").AssertRedirect("/bienvenida/empresa")
	client.Get("/bienvenida/enlace").AssertRedirect("/bienvenida/producto")

	client.Get("/bienvenida/empresa").AssertOK().AssertInertia("Onboarding/Company").
		AssertProp("workspace.name", workspace.Name)
	client.PutJSON("/bienvenida/empresa", map[string]any{
		"name": "Bazar Andino", "whatsapp": "11 5555-0142", "default_currency": "ARS",
	}).AssertRedirect("/bienvenida/producto")
	client.AssertDatabaseHas("workspaces", db.Values{
		"id": workspace.ID, "name": "Bazar Andino", "whatsapp_default": "5491155550142",
	})

	client.Get("/bienvenida/producto").AssertOK().AssertInertia("Onboarding/Product").AssertProp("product", nil)
	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Termo acero 1 L", "sku": "TR-1000", "unit_price": "18.900",
		"box_units": 6, "box_price": "17.200", "pack_units": 24, "pack_price": "15.800",
	}).AssertRedirect("/bienvenida/enlace")

	product, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if product.SKU != "TR-1000" || !product.Active {
		t.Fatalf("product = %+v", product)
	}
	list, err := model.Query[models.PriceList]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !list.IsDefault || list.Currency != models.ARS {
		t.Fatalf("price list = %+v", list)
	}
	prices := wizardPrices(t, client, product.ID, list.ID)
	want := map[string]int64{"Unidad": 1890000, "Caja x6": 1720000, "Bulto x24": 1580000}
	if fmt.Sprint(prices) != fmt.Sprint(want) {
		t.Fatalf("prices = %v, want %v", prices, want)
	}

	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if link.Scope != models.ScopeFull || !link.Active || link.PriceListID != list.ID {
		t.Fatalf("link = %+v", link)
	}
	page := client.Get("/bienvenida/enlace").AssertOK().AssertInertia("Onboarding/Link").
		AssertProp("product_name", "Termo acero 1 L")
	if !strings.Contains(page.Body, "/c/"+link.Token) {
		t.Fatal("the link step should show the catalog link")
	}
	client.Get("/c/" + link.Token).AssertOK()

	client.PostJSON("/bienvenida/listo", map[string]any{"next": "dashboard"}).AssertRedirect(dashboard)
	client.Get("/bienvenida/empresa").AssertRedirect("/admin")
	client.Get("/admin").AssertRedirect(dashboard)
	client.AssertDatabaseMissing("workspaces", db.Values{"id": workspace.ID, "onboarded_at": nil})
}

func TestGoingBackInTheWizardEditsWhatItMade(t *testing.T) {
	client, workspace := onboardingSetup(t)
	ctx := client.Context()

	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate", "sku": "MT-1", "unit_price": "6.400", "box_units": 12,
	}).AssertUnprocessable().AssertInvalid("box_price")
	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate", "sku": "MT-1", "unit_price": "6.400", "pack_price": "5.200",
	}).AssertUnprocessable().AssertInvalid("pack_units")
	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate", "sku": "MT-1", "unit_price": "6.400", "box_units": 12, "box_price": "5.900",
	}).AssertRedirect("/bienvenida/enlace")

	client.Get("/bienvenida/producto").AssertInertia("Onboarding/Product").
		AssertProp("product.sku", "MT-1").AssertProp("product.box.units", 12).
		AssertProp("product.unit_cents", 640000).AssertProp("product.pack", nil).AssertProp("currency", "ARS")
	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate forrado", "sku": "MT-1", "unit_price": "7.000",
	}).AssertRedirect("/bienvenida/enlace")
	client.AssertDatabaseCount("products", 1).AssertDatabaseCount("packaging_tiers", 1).
		AssertDatabaseCount("price_lists", 1).AssertDatabaseCount("catalog_links", 1).
		AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "name": "Mate forrado"})

	client.PutJSON("/bienvenida/empresa", map[string]any{
		"name": workspace.Name, "whatsapp": "123", "default_currency": "USD",
	}).AssertUnprocessable().AssertInvalid("whatsapp")
	client.PutJSON("/bienvenida/empresa", map[string]any{
		"name": workspace.Name, "whatsapp": "12345678", "default_currency": "USD",
	}).AssertUnprocessable().AssertInvalid("whatsapp")
	// Letters are not silently stripped, and the wizard number stays
	// Argentine-only: a foreign number belongs in the members form.
	client.PutJSON("/bienvenida/empresa", map[string]any{
		"name": workspace.Name, "whatsapp": "llamame al 1155550142", "default_currency": "USD",
	}).AssertUnprocessable().AssertInvalid("whatsapp")
	client.PutJSON("/bienvenida/empresa", map[string]any{
		"name": workspace.Name, "whatsapp": "+1 555 123 4567", "default_currency": "USD",
	}).AssertUnprocessable().AssertInvalid("whatsapp")
	for _, typed := range []string{"+54 9 11 5555 0142", "+54 11 5555 0142", "011 5555 0142"} {
		client.PutJSON("/bienvenida/empresa", map[string]any{
			"name": workspace.Name, "whatsapp": typed, "default_currency": "USD",
		}).AssertRedirect("/bienvenida/producto")
		client.AssertDatabaseHas("workspaces", db.Values{"id": workspace.ID, "whatsapp_default": "5491155550142"})
		client.Get("/bienvenida/empresa").AssertInertia("Onboarding/Company").
			AssertProp("whatsapp_local", "11 5555 0142")
	}
	// Prices already entered in pesos must not turn into dollars behind the shared link.
	list, err := model.Query[models.PriceList]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list.Currency != models.ARS {
		t.Fatalf("changing the company currency re-priced the list as %s", list.Currency)
	}
}

// The wizard sends typed major-unit text and Go's ParsePriceText is the only
// parser: grouping and decimal rules that differ between locales must land
// on the Go side, never on a JavaScript re-parse.
func TestWizardParsesTypedPricesWithParsePriceText(t *testing.T) {
	client, workspace := onboardingSetup(t)
	ctx := client.Context()

	invalid := []struct {
		name   string
		fields map[string]any
		field  string
	}{
		{"bad grouping", map[string]any{"unit_price": "1.23,45"}, "unit_price"},
		{"too many decimals", map[string]any{"unit_price": "1234,567"}, "unit_price"},
		{"negative", map[string]any{"unit_price": "-3,50"}, "unit_price"},
		{"empty unit price", map[string]any{"unit_price": ""}, "unit_price"},
		{"over maximum", map[string]any{"unit_price": "10.000.000.000,01"}, "unit_price"},
		{"bad box price", map[string]any{"unit_price": "6.400", "box_units": 12, "box_price": "abc"}, "box_price"},
		{"pack without price", map[string]any{"unit_price": "6.400", "pack_units": 24}, "pack_price"},
	}
	for _, test := range invalid {
		t.Run(test.name, func(t *testing.T) {
			payload := map[string]any{"name": "Mate", "sku": "MT-1"}
			for key, value := range test.fields {
				payload[key] = value
			}
			client.PostJSON("/bienvenida/producto", payload).
				AssertUnprocessable().AssertInvalid(test.field)
		})
	}
	client.AssertDatabaseCount("products", 0)

	// "12,345" is a thousands group to ParsePriceText (12345.00 major), so the
	// stored cents must be the Go reading, not a decimal-comma reading.
	client.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate", "sku": "MT-1", "unit_price": "12,345",
	}).AssertRedirect("/bienvenida/enlace")
	product, err := model.Query[models.Product]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	list, err := model.Query[models.PriceList]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prices := wizardPrices(t, client, product.ID, list.ID)
	unitCents, ok := prices["Unidad"]
	if !ok {
		t.Fatal("stored unit price missing for Unidad tier, want 1234500")
	}
	if unitCents != 1234500 {
		t.Fatalf("stored unit cents = %d, want 1234500 (Go ParsePriceText reading of %q)", unitCents, "12,345")
	}
}

func TestAdminsCanLeaveTheWizardEarly(t *testing.T) {
	client, workspace := onboardingSetup(t)

	client.PostJSON("/bienvenida/listo", map[string]any{"next": "imports"}).
		AssertRedirect(fmt.Sprintf("/admin/%d/imports", workspace.ID))
	client.Get("/bienvenida/producto").AssertRedirect("/admin")
	client.PostJSON("/bienvenida/listo", nil).AssertRedirect("/admin")
}

func TestRepsNeverSeeTheWizard(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	repClient := client.ActingAs(rep.User)

	repClient.Get("/admin").AssertRedirect(fmt.Sprintf("/admin/%d", workspace.ID))
	repClient.Get("/bienvenida/empresa").AssertRedirect("/admin")
	repClient.PostJSON("/bienvenida/producto", map[string]any{
		"name": "Mate", "sku": "MT-1", "unit_price": "1",
	}).AssertRedirect("/admin")
	client.AssertDatabaseCount("products", 0)
}

func onboardingSetup(t *testing.T) (*laraveltest.Client, models.Workspace) {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	return client.ActingAs(admin.User), workspace
}

func wizardPrices(t *testing.T, client *laraveltest.Client, productID, listID int64) map[string]int64 {
	t.Helper()
	tiers, err := model.Query[models.PackagingTier]().WhereEq("product_id", productID).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) == 0 {
		t.Fatal("wizardPrices: no packaging tiers for product, want at least one row")
	}
	prices := map[string]int64{}
	for _, tier := range tiers {
		item, err := model.Query[models.PriceListItem]().
			WhereEq("price_list_id", listID).WhereEq("packaging_tier_id", tier.ID).First(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		prices[tier.Label] = item.UnitPriceCents
	}
	return prices
}
