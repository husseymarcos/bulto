package catalogimport_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/catalogimport"
	"app/database/factories"
	"app/models"
	"app/tests"
)

const sampleSheet = "sku;nombre;categoria;presentacion;unidades;precio\n" +
	"FOC-1;Foco;Iluminación;Unidad;1;10,00\n" +
	"MAL-1;Malo;Iluminación;Unidad;1;gratis\n" +
	"CAB-1;Cable;Accesorios;Unidad;1;5,00\n"

func setupImportTest(t *testing.T) (*laraveltest.Client, models.Workspace, models.WorkspaceMember, models.PriceList) {
	t.Helper()
	client := tests.New(t, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	return client.ActingAs(admin.User), workspace, admin, list
}

func TestSyncConfirmReusesParsedSheet(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()

	path := "imports/sync-reuse.csv"
	if err := storage.Put(ctx, path, []byte(sampleSheet)); err != nil {
		t.Fatal(err)
	}
	review := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: path,
	}
	if err := model.Create(ctx, &review); err != nil {
		t.Fatal(err)
	}
	summary, err := catalogimport.Summarize(ctx, review)
	if err != nil {
		t.Fatal(err)
	}

	reads := catalogimport.CountReadsForTest(t)
	ended, err := catalogimport.Confirm(ctx, admin, review, summary.Version, false)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !ended {
		t.Fatal("ended = false, want true for sync import")
	}
	// The sheet Summarize parsed above is retained for the pending review,
	// so Confirm re-parses nothing: neither its own Summarize nor Handle.
	if *reads != 0 {
		t.Fatalf("storage reads/parses during Confirm = %d, want 0", *reads)
	}

	imp, err := model.Query[models.CatalogImport]().WhereEq("workspace_id", workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Status != models.ImportCompleted || imp.ImportedRows != 2 || imp.FailedRows != 1 || imp.TotalRows != 3 {
		t.Fatalf("import outcome = %+v, want completed 2 imported / 1 failed", imp)
	}
}

func TestSyncStartUnreadableFileRecordsFailureWithoutRereading(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace.State(factories.Onboarding))
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(admin.User)
	ctx := client.Context()

	reads := catalogimport.CountReadsForTest(t)
	client.Upload("/bienvenida/importar", url.Values{},
		webtest.File{Field: "file", Name: "roto.csv", Content: []byte("precio\n10\n")}).
		AssertRedirect("/bienvenida/producto")

	if *reads != 1 {
		t.Fatalf("storage reads/parses during Start = %d, want 1", *reads)
	}
	imp, err := model.Query[models.CatalogImport]().WhereEq("workspace_id", workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Status != models.ImportFailed {
		t.Fatalf("import status = %s, want %s (errors: %+v)", imp.Status, models.ImportFailed, imp.Errors.V)
	}
	if len(imp.Errors.V) != 1 || !strings.Contains(imp.Errors.V[0].Message, "Falta la columna") {
		t.Fatalf("import errors = %+v, want wholesaler FileError message", imp.Errors.V)
	}
}

func TestAsyncHandleFallbackReadsFromStorage(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()

	path := "imports/async-fallback.csv"
	if err := storage.Put(ctx, path, []byte(sampleSheet)); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: path, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}

	reads := catalogimport.CountReadsForTest(t)
	if err := (catalogimport.ImportCatalog{ImportID: imp.ID}).Handle(ctx); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if *reads != 1 {
		t.Fatalf("storage reads/parses during async Handle = %d, want 1", *reads)
	}
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ImportCompleted || got.ImportedRows != 2 || got.FailedRows != 1 {
		t.Fatalf("import outcome = %+v, want completed 2 imported / 1 failed", got)
	}
}

func TestHandleIgnoresMismatchedParsedSheetPath(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()

	path := "imports/real-sheet.csv"
	if err := storage.Put(ctx, path, []byte(sampleSheet)); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: path, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}

	reads := catalogimport.CountReadsForTest(t)
	mismatchedCtx := catalogimport.WithParsedSheetPathForTest(ctx, "imports/other-sheet.csv")
	if err := (catalogimport.ImportCatalog{ImportID: imp.ID}).Handle(mismatchedCtx); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if *reads != 1 {
		t.Fatalf("storage reads/parses with mismatched context path = %d, want 1", *reads)
	}
	got, err := model.Find[models.CatalogImport](ctx, imp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.ImportCompleted || got.ImportedRows != 2 {
		t.Fatalf("import outcome = %+v, want completed 2 imported", got)
	}
}

// Imports ride their own queue lane (see config/deploy.yml), ahead of photo
// jobs but behind mail, worked by one writer-bound worker.
func TestImportCatalogRunsOnTheImportsQueue(t *testing.T) {
	if got := (catalogimport.ImportCatalog{}).JobOptions().Queue; got != "imports" {
		t.Fatalf("JobOptions().Queue = %q, want %q", got, "imports")
	}
}
