// Package catalogimport owns a price-list import from upload to outcome:
// which files it accepts, the job that applies them in chunks, how far it
// got, and what went wrong, worded for the wholesaler. The admin importer
// and the setup wizard both go through it.
package catalogimport

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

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

// Start stores the spreadsheet and queues its import into the price list,
// which the caller has checked belongs to the member's workspace. The wizard
// uses it: a new catalog has nothing to review.
func Start(r *web.Request, member models.WorkspaceMember, priceListID int64, file *web.Upload) error {
	storagePath, err := storeUpload(r, member, file)
	if err != nil {
		return err
	}
	return enqueue(r, models.CatalogImport{
		WorkspaceID: member.WorkspaceID, PriceListID: priceListID, ImportedByMemberID: member.ID,
		Filename: file.Name, StoragePath: storagePath,
	}, func(context.Context) error { return nil })
}

// enqueue records an import and queues its job. claim runs in the same
// transaction as the record; when it fails, nothing is imported and the file
// is left alone.
func enqueue(ctx context.Context, imp models.CatalogImport, claim func(context.Context) error) error {
	imp.Status = models.ImportQueued
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := claim(ctx); err != nil {
			return err
		}
		return model.Create(ctx, &imp)
	})
	if err != nil {
		return err
	}
	// The record is committed: a request canceled now must not leave it queued
	// with no job.
	ctx = context.WithoutCancel(ctx)
	if _, err := queue.Dispatch(ctx, ImportCatalog{ImportID: imp.ID}); err != nil {
		_ = recordFailure(ctx, imp.ID, interruptedMessage)
		return err
	}
	return nil
}
