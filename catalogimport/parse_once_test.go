package catalogimport_test

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/catalogimport"
	"app/database/factories"
	"app/internal/spreadsheet"
	"app/models"
)

func sheetCSV(n int) []byte {
	var b strings.Builder
	b.Grow(n * 64)
	b.WriteString("sku;nombre;categoria;presentacion;unidades;precio\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "SKU-%06d;Producto %d;Cat %d;Unidad;1;10,00\n", i, i, i%8)
	}
	return []byte(b.String())
}

func sheetXLSX(t *testing.T, n int) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if err := sw.SetRow("A1", []any{"sku", "nombre", "categoria", "presentacion", "unidades", "precio"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		cell, err := excelize.CoordinatesToCellName(1, i+2)
		if err != nil {
			t.Fatal(err)
		}
		if err := sw.SetRow(cell, []any{fmt.Sprintf("SKU-%06d", i), fmt.Sprintf("Producto %d", i), fmt.Sprintf("Cat %d", i%8), "Unidad", 1, "10,00"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadReviewFile(client *laraveltest.Client, base string, listID int64, filename string, data []byte) *webtest.Response {
	return client.From(base+"/imports").Upload(base+"/import-reviews", url.Values{"price_list_id": {fmt.Sprint(listID)}},
		webtest.File{Field: "file", Name: filename, Content: data})
}

func soleReviewOf(t *testing.T, client *laraveltest.Client) models.ImportReview {
	t.Helper()
	review, err := model.Query[models.ImportReview]().Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func wantReads(t *testing.T, leg string, reads *int, want int) {
	t.Helper()
	if *reads != want {
		t.Fatalf("storage reads/parses during %s = %d, want %d", leg, *reads, want)
	}
}

// The reviewed flow parses the sheet once, at Upload. Showing the review
// (a fresh request, here also the followed redirect) and confirming it
// reuse that parse within the process.
func TestReviewedSyncImportParsesOnce(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()
	base := fmt.Sprintf("/admin/%d", workspace.ID)
	reads := catalogimport.CountReadsForTest(t)

	*reads = 0
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	// One parse covers Upload and the Show the redirect lands on.
	wantReads(t, "Upload+Show", reads, 1)

	review := soleReviewOf(t, client)
	*reads = 0
	summary, err := catalogimport.Summarize(ctx, review)
	if err != nil {
		t.Fatal(err)
	}
	wantReads(t, "Summarize", reads, 0)

	*reads = 0
	ended, err := catalogimport.Confirm(ctx, admin, review, summary.Version, false)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !ended {
		t.Fatal("ended = false, want true for sync import")
	}
	wantReads(t, "Confirm", reads, 0)

	imp, err := model.Query[models.CatalogImport]().WhereEq("workspace_id", workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Status != models.ImportCompleted || imp.ImportedRows != 2 || imp.FailedRows != 1 || imp.TotalRows != 3 {
		t.Fatalf("import outcome = %+v, want completed 2 imported / 1 failed", imp)
	}
}

// Past the sync row cap the review legs still parse once; the queued worker
// re-reads the file, because the parsed form does not travel with the job.
func TestReviewedAsyncImportParsesOncePerProcess(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
		data     []byte
	}{
		{"csv", "precios.csv", sheetCSV(2500)},
		{"xlsx", "precios.xlsx", sheetXLSX(t, 2500)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, workspace, admin, list := setupImportTest(t)
			ctx := client.Context()
			base := fmt.Sprintf("/admin/%d", workspace.ID)
			queued := queuetest.New(client)
			reads := catalogimport.CountReadsForTest(t)

			*reads = 0
			uploadReviewFile(client, base, list.ID, tc.filename, tc.data)
			wantReads(t, "Upload+Show", reads, 1)

			review := soleReviewOf(t, client)
			*reads = 0
			summary, err := catalogimport.Summarize(ctx, review)
			if err != nil {
				t.Fatal(err)
			}
			wantReads(t, "Summarize", reads, 0)

			*reads = 0
			ended, err := catalogimport.Confirm(ctx, admin, review, summary.Version, false)
			if err != nil {
				t.Fatalf("Confirm: %v", err)
			}
			if ended {
				t.Fatal("ended = true, want false for queued import")
			}
			wantReads(t, "Confirm", reads, 0)
			pushed := queued.Pushed[catalogimport.ImportCatalog]()
			if len(pushed) != 1 {
				t.Fatalf("pushed %d jobs, want 1", len(pushed))
			}

			*reads = 0
			if err := (catalogimport.ImportCatalog{ImportID: pushed[0].Job.ImportID}).Handle(client.Context()); err != nil {
				t.Fatalf("Handle: %v", err)
			}
			wantReads(t, "worker Handle", reads, 1)

			imp, err := model.Query[models.CatalogImport]().WhereEq("workspace_id", workspace.ID).Sole(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if imp.Status != models.ImportCompleted || imp.ImportedRows != 2500 || imp.FailedRows != 0 {
				t.Fatalf("import outcome = %+v, want completed 2500 imported", imp)
			}
		})
	}
}

// A sheet already carried in ctx (the #213 mechanism) is reused by
// Summarize, with the same Version as a fresh read.
func TestSummarizeReusesContextSheet(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()

	pathA := "imports/ctx-sheet-a.csv"
	pathB := "imports/ctx-sheet-b.csv"
	for _, path := range []string{pathA, pathB} {
		if err := storage.Put(ctx, path, []byte(sampleSheet)); err != nil {
			t.Fatal(err)
		}
	}
	reviewA := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: pathA,
	}
	reviewB := reviewA
	reviewB.StoragePath = pathB
	if err := model.Create(ctx, &reviewA); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &reviewB); err != nil {
		t.Fatal(err)
	}

	reads := catalogimport.CountReadsForTest(t)
	direct, err := catalogimport.Summarize(ctx, reviewA)
	if err != nil {
		t.Fatal(err)
	}
	wantReads(t, "direct Summarize", reads, 1)

	rows, unread, err := spreadsheet.Read(pathB, []byte(sampleSheet))
	if err != nil {
		t.Fatal(err)
	}
	viaCtx := catalogimport.WithParsedSheetForTest(ctx, pathB, rows, unread)
	*reads = 0
	reused, err := catalogimport.Summarize(viaCtx, reviewB)
	if err != nil {
		t.Fatal(err)
	}
	wantReads(t, "Summarize with ctx sheet", reads, 0)
	if reused.Version != direct.Version {
		t.Fatalf("Version = %q, want %q (same inputs, same Version)", reused.Version, direct.Version)
	}
}

// Retaining the parse must not mask a catalog that moved after Show:
// Confirm still recomputes the plan and answers ErrReviewChanged, and the
// member can confirm the fresh summary afterwards.
func TestConfirmAfterCatalogChangeStillAnswersStale(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()
	base := fmt.Sprintf("/admin/%d", workspace.ID)
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	review := soleReviewOf(t, client)

	summary, err := catalogimport.Summarize(ctx, review)
	if err != nil {
		t.Fatal(err)
	}
	client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "TARDE"
		p.Active = true
	})

	reads := catalogimport.CountReadsForTest(t)
	if _, err := catalogimport.Confirm(ctx, admin, review, summary.Version, false); err == nil {
		t.Fatal("Confirm with stale Version succeeded, want ErrReviewChanged")
	} else if err != catalogimport.ErrReviewChanged {
		t.Fatalf("Confirm error = %v, want ErrReviewChanged", err)
	}
	wantReads(t, "stale Confirm", reads, 0)

	soleReviewOf(t, client)
	imports, err := model.Query[models.CatalogImport]().WhereEq("workspace_id", workspace.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if imports != 0 {
		t.Fatalf("%d imports created by a stale Confirm, want 0", imports)
	}

	fresh, err := catalogimport.Summarize(ctx, review)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Version == summary.Version {
		t.Fatal("Version unchanged after the catalog moved")
	}
	*reads = 0
	ended, err := catalogimport.Confirm(ctx, admin, review, fresh.Version, false)
	if err != nil {
		t.Fatalf("Confirm with fresh Version: %v", err)
	}
	if !ended {
		t.Fatal("ended = false, want true for sync import")
	}
	wantReads(t, "fresh Confirm", reads, 0)
}

// A file that cannot be read is refused at Upload exactly as before: same
// validation error, no review left behind, and no retained sheet.
func TestCorruptUploadLeavesNoReview(t *testing.T) {
	client, workspace, _, list := setupImportTest(t)
	base := fmt.Sprintf("/admin/%d", workspace.ID)
	reads := catalogimport.CountReadsForTest(t)

	*reads = 0
	uploadReviewFile(client, base, list.ID, "roto.csv", []byte("precio\n10\n")).
		AssertInvalid("file")
	wantReads(t, "corrupt Upload", reads, 1)

	count, err := model.Query[models.ImportReview]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("%d reviews left by a corrupt Upload, want 0", count)
	}

	// Nothing poisoned: a valid upload right after works and is retained.
	*reads = 0
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	wantReads(t, "valid Upload after corrupt", reads, 1)
	review := soleReviewOf(t, client)
	*reads = 0
	if _, err := catalogimport.Summarize(client.Context(), review); err != nil {
		t.Fatal(err)
	}
	wantReads(t, "Summarize after valid Upload", reads, 0)
}

// Discarding a review drops its retained sheet: the file is gone with it,
// so a later read fails as it would have before instead of serving the
// retained parse.
func TestDiscardEvictsRetainedSheet(t *testing.T) {
	client, workspace, _, list := setupImportTest(t)
	ctx := client.Context()
	base := fmt.Sprintf("/admin/%d", workspace.ID)
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	review := soleReviewOf(t, client)

	client.DeleteJSON(fmt.Sprintf("%s/import-reviews/%d", base, review.ID)).
		AssertRedirect(base + "/imports")

	reads := catalogimport.CountReadsForTest(t)
	if _, err := catalogimport.Summarize(ctx, review); err == nil {
		t.Fatal("Summarize of a discarded review succeeded, want read error")
	}
	wantReads(t, "Summarize after Discard", reads, 1)
}

// A read that fails is never retained: every attempt reads again.
func TestSummarizeMissingFileIsNotRetained(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()
	review := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "fantasma.csv", StoragePath: "imports/no-existe.csv",
	}
	if err := model.Create(ctx, &review); err != nil {
		t.Fatal(err)
	}

	reads := catalogimport.CountReadsForTest(t)
	for range 2 {
		if _, err := catalogimport.Summarize(ctx, review); err == nil {
			t.Fatal("Summarize of a missing file succeeded, want read error")
		}
	}
	wantReads(t, "two Summarize attempts on a missing file", reads, 2)
}
