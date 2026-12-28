package feature_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/internal/spreadsheet"
	"app/models"
	"app/tests"
)

func wizardImportSetup(t *testing.T, with ...laraveltest.Option) (*laraveltest.Client, models.Workspace) {
	t.Helper()
	client := tests.New(t, with...)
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
		AssertProp("import.errors.0.message", `Falta la columna "sku".`)
	client.Get("/bienvenida/enlace").AssertRedirect("/bienvenida/producto")
}

// Pages ship at most 200 of an import's errors; failed_rows keeps the
// true count.
func TestTheWizardImportShipsAtMost200Errors(t *testing.T) {
	client, workspace := wizardImportSetup(t)
	storeImportWithManyErrors(t, client, workspace, 250)

	client.Get("/bienvenida/producto").AssertInertia("Onboarding/Product").
		AssertProp("import.failed_rows", 250).
		AssertProp("import.errors.199.row", 200).
		AssertPropMissing("import.errors.200").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("import.errors", 200)
		})
}

func TestTypingAProductAfterAnImportLeavesImportedOnesAlone(t *testing.T) {
	client, workspace := wizardImportSetup(t)

	uploadToWizard(client, "lista.csv", []byte("sku,nombre,precio\nA-1,Taza,100\n"))
	client.PostJSON("/bienvenida/producto", map[string]any{"name": "Mate", "sku": "M-1", "unit_price": "6.400"}).
		AssertRedirect("/bienvenida/enlace")
	client.AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "A-1", "name": "Taza"}).
		AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "M-1", "name": "Mate"})
}

// A long import commits in chunks, so the catalog already holds imported
// products while the import still runs.
func TestTypingAProductWhileAnImportRunsLeavesImportedOnesAlone(t *testing.T) {
	for _, status := range []models.ImportStatus{models.ImportQueued, models.ImportRunning} {
		t.Run(string(status), func(t *testing.T) {
			client, workspace := wizardImportSetup(t)
			storeImport(t, client, workspace, status, 0)
			client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU, p.Name = "A-1", "Taza" })

			client.Get("/bienvenida/producto").AssertProp("product", nil)
			client.PostJSON("/bienvenida/producto", map[string]any{"name": "Mate", "sku": "M-1", "unit_price": "6.400"}).
				AssertRedirect("/bienvenida/enlace")
			client.AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "A-1", "name": "Taza"}).
				AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "M-1", "name": "Mate"})
		})
	}
}

func TestTheTypedProductStaysEditableAfterAnImportThatAddedNothing(t *testing.T) {
	client, workspace := wizardImportSetup(t)
	storeImport(t, client, workspace, models.ImportFailed, 0)
	client.PostJSON("/bienvenida/producto", map[string]any{"name": "Mate", "sku": "M-1", "unit_price": "6.400"})
	client.PostJSON("/bienvenida/producto", map[string]any{"name": "Mate imperial", "sku": "M-1", "unit_price": "6.400"}).
		AssertRedirect("/bienvenida/enlace")
	client.AssertDatabaseCount("products", 1).
		AssertDatabaseHas("products", db.Values{"workspace_id": workspace.ID, "sku": "M-1", "name": "Mate imperial"})
}

func storeImport(t *testing.T, client *laraveltest.Client, workspace models.Workspace, status models.ImportStatus, imported int64) {
	t.Helper()
	ctx := client.Context()
	member, err := model.Query[models.WorkspaceMember]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.IsDefault = true })
	if err := model.Create(ctx, &models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: member.ID,
		Filename: "lista.csv", StoragePath: "imports/lista.csv", Status: status, ImportedRows: imported,
	}); err != nil {
		t.Fatal(err)
	}
}

// storeImportWithManyErrors stores a completed import whose every row was
// rejected, so both import pages must trim what they ship.
func storeImportWithManyErrors(t *testing.T, client *laraveltest.Client, workspace models.Workspace, failed int64) {
	t.Helper()
	ctx := client.Context()
	member, err := model.Query[models.WorkspaceMember]().WhereEq("workspace_id", workspace.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	list := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.IsDefault = true })
	errs := make([]spreadsheet.RowError, failed)
	for i := range errs {
		errs[i] = spreadsheet.RowError{Row: int64(i + 1), Message: fmt.Sprintf("error %d", i+1)}
	}
	if err := model.Create(ctx, &models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: member.ID,
		Filename: "lista.csv", StoragePath: "imports/lista.csv", Status: models.ImportCompleted,
		TotalRows: failed, FailedRows: failed, Errors: db.NewJSON(errs),
	}); err != nil {
		t.Fatal(err)
	}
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

// Waiting for the worker takes longer than a usual price list takes to import.
// No worker runs here, so only an import made in the request can end.
func TestOnlyALongImportWaitsForTheWorker(t *testing.T) {
	for _, tc := range []struct {
		rows int
		want models.ImportStatus
	}{{2000, models.ImportCompleted}, {2001, models.ImportQueued}} {
		client, _ := wizardImportSetup(t, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database"}))
		var sheet strings.Builder
		sheet.WriteString("sku,nombre,precio\n")
		for i := range tc.rows {
			fmt.Fprintf(&sheet, "A-%d,Taza,100\n", i)
		}
		uploadToWizard(client, "lista.csv", []byte(sheet.String())).AssertRedirect("/bienvenida/producto")
		client.Get("/bienvenida/producto").AssertProp("import.status", string(tc.want))
	}
}
