package feature_test

import (
	"os"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func wizardImportSetup(t *testing.T) (*laraveltest.Client, models.Workspace) {
	t.Helper()
	client := tests.New(t, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	return client.ActingAs(admin.User), workspace
}

func uploadToWizard(client *laraveltest.Client, name string, content []byte) *webtest.Response {
	return client.Upload("/bienvenida/importar", nil, webtest.File{Field: "file", Name: name, Content: content})
}

// The downloadable template is the example admins copy, so it must import
// whole, and the wizard must carry on to a link that opens the catalog.
func TestTheWizardImportsTheTemplateAndReachesTheLink(t *testing.T) {
	client, workspace := wizardImportSetup(t)
	template, err := os.ReadFile("../../public/plantilla-bulto.xlsx")
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/bienvenida/producto").AssertProp("import", nil)
	uploadToWizard(client, "lista.xlsx", template).AssertRedirect("/bienvenida/producto")
	client.Get("/bienvenida/producto").AssertInertia("Onboarding/Product").
		AssertProp("import.status", "completed").
		AssertProp("import.imported_rows", 5).
		AssertProp("import.failed_rows", 0).
		AssertProp("product", nil)
	client.AssertDatabaseCount("products", 2)

	client.Get("/bienvenida/enlace").AssertOK().AssertProp("product_name", "Termo acero inoxidable 1 L")
	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", workspace.ID).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.NewBrowser().Get("/c/"+link.Token).AssertOK().
		AssertProp("products.0.tiers.1.unit_price_cents", "1720000")
}

func TestAFailedWizardImportIsReportedAndCannotSkipAhead(t *testing.T) {
	client, _ := wizardImportSetup(t)

	uploadToWizard(client, "lista.csv", []byte("codigo,producto\nA,B\n")).AssertRedirect("/bienvenida/producto")
	client.Get("/bienvenida/producto").AssertProp("import.status", "failed").
		AssertProp("import.errors.0.message", `missing required column "sku"`)
	client.Get("/bienvenida/enlace").AssertRedirect("/bienvenida/producto")
}

func TestTypingAProductAfterAnImportLeavesImportedOnesAlone(t *testing.T) {
	client, workspace := wizardImportSetup(t)

	uploadToWizard(client, "lista.csv", []byte("sku,nombre,precio\nA-1,Taza,100\n"))
	client.PostJSON("/bienvenida/producto", map[string]any{"name": "Mate", "sku": "M-1", "unit_price": "6.400"}).
		AssertRedirect("/bienvenida/enlace")
	client.AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "A-1", "name": "Taza"}).
		AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "M-1", "name": "Mate"})
}

func TestRepsCannotImportThroughTheWizard(t *testing.T) {
	client, workspace := wizardImportSetup(t)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))

	uploadToWizard(client.ActingAs(rep.User), "lista.csv", []byte("sku,nombre\nA,B\n")).AssertRedirect("/admin")
	client.AssertDatabaseCount("catalog_imports", 0)
}

// Excel in Spanish on Windows saves CSV with semicolons in Windows-1252.
func TestTheWizardImportsACSVSavedBySpanishExcel(t *testing.T) {
	client, workspace := wizardImportSetup(t)

	uploadToWizard(client, "lista.csv", []byte("sku;nombre;presentaci\xf3n;unidades;precio\r\nA-1;Pa\xf1o;Unidad;1;1.250,50\r\n")).
		AssertRedirect("/bienvenida/producto")
	client.Get("/bienvenida/producto").AssertProp("import.status", "completed").AssertProp("import.imported_rows", 1)
	client.AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "A-1", "name": "Paño"}).
		AssertDatabaseHas("price_list_items", db.Values{"unit_price_cents": 125050})
}

func TestTheWizardRejectsFilesThatAreNotSpreadsheets(t *testing.T) {
	client, _ := wizardImportSetup(t)

	uploadToWizard(client, "lista.txt", []byte("sku;nombre\nA;B\n")).AssertInvalid("file")
	uploadToWizard(client, "lista.csv", []byte("%PDF-1.7\n")).AssertInvalid("file")
	client.AssertDatabaseCount("catalog_imports", 0)
}
