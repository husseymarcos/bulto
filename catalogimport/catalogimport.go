// Package catalogimport owns a price-list import from upload to outcome:
// which files it accepts, the job that applies them in chunks, how far it
// got, and what went wrong, worded for the wholesaler. The admin importer
// and the setup wizard both go through it.
package catalogimport

import (
	"context"
	"fmt"

	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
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
// which the caller has checked belongs to the member's workspace.
func Start(r *web.Request, member models.WorkspaceMember, priceListID int64, file *web.Upload) error {
	storagePath, err := file.Store(r, storage.From(r), fmt.Sprintf("imports/%d", member.WorkspaceID))
	if err != nil {
		return err
	}
	imp := models.CatalogImport{
		WorkspaceID: member.WorkspaceID, PriceListID: priceListID, ImportedByMemberID: member.ID,
		Filename: file.Name, StoragePath: storagePath, Status: models.ImportQueued,
	}
	if err := model.Create(r, &imp); err != nil {
		_ = storage.Delete(r, storagePath)
		return err
	}
	if _, err := queue.Dispatch(r, ImportCatalog{ImportID: imp.ID}); err != nil {
		_ = recordFailure(r, imp.ID, interruptedMessage)
		return err
	}
	return nil
}
