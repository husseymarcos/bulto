// Package catalogimport owns a price-list import from upload to outcome:
// which files it accepts, the job that applies them in chunks, how far it
// got, and what went wrong, worded for the wholesaler. The admin importer
// and the setup wizard both go through it.
package catalogimport

import (
	"context"
	"log/slog"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/spreadsheet"
	"app/models"
)

type parsedSheetKey struct{}

// parsedSheet carries the result of reading a stored spreadsheet into the
// synchronous DispatchSync call so ImportCatalog.Handle does not read storage
// and parse the file a second time.
type parsedSheet struct {
	path   string
	rows   []spreadsheet.Row
	unread []spreadsheet.RowError
	err    error
}

func withParsedSheet(ctx context.Context, sheet parsedSheet) context.Context {
	return context.WithValue(ctx, parsedSheetKey{}, sheet)
}

func parsedSheetFrom(ctx context.Context, path string) (parsedSheet, bool) {
	sheet, ok := ctx.Value(parsedSheetKey{}).(parsedSheet)
	if !ok || sheet.path == "" || sheet.path != path {
		return parsedSheet{}, false
	}
	return sheet, true
}

// sheetCache retains the parsed sheets of reviews still awaiting a decision,
// so showing and confirming a review do not read and parse the same file
// again. Storage paths are unique per upload and the file at a path is never
// rewritten, so a hit is always the sheet that was uploaded. An entry leaves
// when its review is confirmed or discarded. The cache is process-local
// only: a miss, or another process, simply reads the file as before.
var sheetCache = struct {
	sync.Mutex
	sheets map[string]parsedSheet
}{sheets: map[string]parsedSheet{}}

// maxCachedSheets bounds retained sheets. Beyond it the cache starts over
// rather than growing without bound; an evicted review is re-parsed on its
// next read, which is always correct.
const maxCachedSheets = 128

func cachedSheet(path string) (parsedSheet, bool) {
	sheetCache.Lock()
	defer sheetCache.Unlock()
	sheet, ok := sheetCache.sheets[path]
	return sheet, ok
}

func cacheSheet(sheet parsedSheet) {
	if sheet.path == "" || sheet.err != nil {
		return
	}
	sheetCache.Lock()
	defer sheetCache.Unlock()
	if _, ok := sheetCache.sheets[sheet.path]; !ok && len(sheetCache.sheets) >= maxCachedSheets {
		clear(sheetCache.sheets)
	}
	sheetCache.sheets[sheet.path] = sheet
}

func evictCachedSheet(path string) {
	sheetCache.Lock()
	defer sheetCache.Unlock()
	delete(sheetCache.sheets, path)
}

// MaxKilobytes caps an uploaded spreadsheet.
const MaxKilobytes = 10240

// Spreadsheet requires an uploaded .csv or .xlsx. Excel in Spanish separates
// CSV columns with semicolons, which content detection reports as plain text,
// so the filename has to tell those apart from other text files.
func Spreadsheet(file **web.Upload) rule.FieldRules {
	const wrongType = "Subí un archivo .xlsx o .csv."
	return rule.Field(file, rule.Required.Message("Elegí un archivo."),
		rule.Extensions("csv", "xlsx").Message(wrongType),
		rule.Mimes("csv", "txt", "xlsx").Message(wrongType),
		rule.Max(MaxKilobytes).Message("El archivo supera los 10 MB."))
}

// MayHaveAddedProducts reports whether any import has written, or may be
// about to write, products into the workspace.
func MayHaveAddedProducts(ctx context.Context, workspaceID int64) (bool, error) {
	return model.Query[models.CatalogImport]().WhereEq("workspace_id", workspaceID).
		WhereGroup(func(q *model.Builder[models.CatalogImport]) *model.Builder[models.CatalogImport] {
			return q.WhereIn("status", []models.ImportStatus{models.ImportQueued, models.ImportRunning}).
				OrWhereGt("imported_rows", 0)
		}).
		Exists(ctx)
}

// Start stores the spreadsheet and imports it into the price list,
// which the caller has checked belongs to the member's workspace. The wizard
// uses it: a new catalog has nothing to review.
func Start(r *web.Request, member models.WorkspaceMember, priceListID int64, file *web.Upload) error {
	storagePath, err := storeUpload(r, member, file)
	if err != nil {
		return err
	}
	// A file that can't be read has no rows: the import records why.
	rows, unread, readErr := readSheet(r, storagePath)
	_, err = run(r, models.CatalogImport{
		WorkspaceID: member.WorkspaceID, PriceListID: priceListID, ImportedByMemberID: member.ID,
		Filename: file.Name, StoragePath: storagePath,
	}, parsedSheet{path: storagePath, rows: rows, unread: unread, err: readErr}, func(context.Context) error { return nil })
	return err
}

// maxRowsNow is the most rows imported before answering the member. They take
// well under a second, less than the worker and the page's polling take to
// notice a queued job.
const maxRowsNow = 2000

// run records an import of a file with that many rows and applies it: right
// away when it is small, or else in the queue. It reports whether the import
// ended, well or not: the record says how. claim runs in the same transaction
// as the record; when it fails, nothing is imported and the file is left alone.
func run(ctx context.Context, imp models.CatalogImport, sheet parsedSheet, claim func(context.Context) error) (ended bool, err error) {
	imp.Status = models.ImportQueued
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := claim(ctx); err != nil {
			return err
		}
		return model.Create(ctx, &imp)
	})
	if err != nil {
		return false, err
	}
	// The record is committed: a request canceled now must not leave it queued
	// with no job.
	ctx = context.WithoutCancel(ctx)
	job := ImportCatalog{ImportID: imp.ID}
	if len(sheet.rows) <= maxRowsNow {
		if err := queue.DispatchSync(withParsedSheet(ctx, sheet), job); err != nil {
			// The job's Failed already told the member.
			slog.ErrorContext(ctx, "importing a price list failed", "import", imp.ID, "err", err)
		}
		return true, nil
	}
	if _, err := queue.Dispatch(ctx, job); err != nil {
		_ = recordFailure(ctx, imp.ID, interruptedMessage)
		return false, err
	}
	return false, nil
}
