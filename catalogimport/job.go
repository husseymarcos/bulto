package catalogimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"

	"app/catalogwrite"
	"app/internal/spreadsheet"
	"app/models"
)

// errImporterNotAdmin aborts the whole import when the member who queued
// it is no longer an active admin of the workspace.
var errImporterNotAdmin = errors.New("catalogimport: importer is no longer an active admin of this workspace")

// importChunkSize bounds how many rows one chunk transaction applies
// before committing and re-checking the importer's admin membership.
const importChunkSize = 1000

// ImportCatalog reads one stored spreadsheet (CSV or XLSX) and applies it to
// the spreadsheet. Existing SKUs update in place, so shared catalog links keep
// pointing at the same products. Rows run in bounded chunks, and a bad
// row is recorded on the import and never aborts the valid rows. The
// messages it records are shown to the wholesaler as they are.
type ImportCatalog struct {
	ImportID int64
}

func (ImportCatalog) JobName() string { return "import-catalog" }

// JobOptions routes imports to their own lane (config/deploy.yml): one
// writer-bound worker, so an import never waits behind photo jobs.
func (ImportCatalog) JobOptions() queue.Options { return queue.Options{Queue: "imports"} }

func (j ImportCatalog) Handle(ctx context.Context) error {
	imp, err := model.Find[models.CatalogImport](ctx, j.ImportID)
	if err != nil {
		return err
	}
	fail := func(message string) error { return recordFailure(ctx, imp.ID, message) }
	if _, err := models.RequireActiveAdminByMemberID(ctx, imp.ImportedByMemberID, imp.WorkspaceID); err != nil {
		if errors.Is(err, models.ErrMemberNotActive) || errors.Is(err, models.ErrMemberNotAdmin) {
			return fail(demotedMessage)
		}
		return err
	}
	listed, err := model.Query[models.PriceList]().
		WhereEq("id", imp.PriceListID).WhereEq("workspace_id", imp.WorkspaceID).Exists(ctx)
	if err != nil {
		return err
	}
	if !listed {
		return fail("La lista de precios elegida ya no existe.")
	}

	var rows []spreadsheet.Row
	var unread []spreadsheet.RowError
	if sheet, ok := parsedSheetFrom(ctx, imp.StoragePath); ok {
		rows, unread, err = sheet.rows, sheet.unread, sheet.err
	} else {
		rows, unread, err = readSheet(ctx, imp.StoragePath)
	}
	if err != nil {
		return fail(err.Error())
	}

	if err := model.Update(ctx, &imp, db.Values{"status": models.ImportRunning}); err != nil {
		return err
	}
	imported, errs := int64(0), slices.Clone(unread)
	for start := 0; start < len(rows); start += importChunkSize {
		end := min(start+importChunkSize, len(rows))
		count, chunkErrs, err := applyImportChunk(ctx, imp, imported, rows[start:end])
		if errors.Is(err, errImporterNotAdmin) {
			return fail(demotedMessage)
		}
		if err != nil {
			return err
		}
		imported += count
		errs = append(errs, chunkErrs...)
	}
	if imported > 0 {
		err := arrange(ctx, imp, rows)
		if errors.Is(err, models.ErrMemberNotActive) || errors.Is(err, models.ErrMemberNotAdmin) {
			return fail(demotedMessage)
		}
		if err != nil {
			return err
		}
	}
	failed := int64(len(errs))
	return model.Update(ctx, &imp, db.Values{
		"status": models.ImportCompleted, "total_rows": imported + failed,
		"imported_rows": imported, "failed_rows": failed, "errors_json": db.NewJSON(errs),
	})
}

// arrange does what only the whole file can tell, once its rows are in: the
// order of the categories, and that the products it left out can go.
func arrange(ctx context.Context, imp models.CatalogImport, rows []spreadsheet.Row) error {
	return models.WithWorkspaceAdminByMemberID(ctx, imp.ImportedByMemberID, imp.WorkspaceID, func(tx context.Context, _ models.WorkspaceMember) error {
		var categories []string
		seen := map[string]bool{}
		for _, row := range rows {
			if row.Category != nil && !seen[*row.Category] {
				seen[*row.Category] = true
				categories = append(categories, *row.Category)
			}
		}
		writes := catalogwrite.New(imp.WorkspaceID)
		if err := writes.OrderCategories(tx, categories); err != nil {
			return err
		}
		if imp.HideProductIDs == nil {
			return nil
		}
		return writes.HideProducts(tx, imp.HideProductIDs.V)
	})
}

// Failed closes an import whose job gave up, so nobody waits on it forever.
func (j ImportCatalog) Failed(ctx context.Context, _ error) error {
	return recordFailure(ctx, j.ImportID, interruptedMessage)
}

const (
	demotedMessage     = "Quien subió el archivo ya no es administrador de esta empresa."
	interruptedMessage = "La importación se interrumpió. Volvé a subir el archivo: no se duplica nada."
)

// recordFailure ends an import early. Rows its finished chunks brought in stay
// counted in imported_rows.
func recordFailure(ctx context.Context, importID int64, message string) error {
	_, err := model.Query[models.CatalogImport]().WhereEq("id", importID).Update(ctx, db.Values{
		"status": models.ImportFailed, "errors_json": db.NewJSON([]spreadsheet.RowError{{Message: message}}),
	})
	return err
}

// rowMessage words why the catalog writer rejected a row the spreadsheet
// reader accepted.
func rowMessage(ctx context.Context, row spreadsheet.Row, err error) string {
	switch {
	case errors.Is(err, catalogwrite.ErrPriceTooLarge):
		return "el precio supera el máximo permitido."
	case errors.Is(err, catalogwrite.ErrCategoryName) && row.Category != nil:
		return fmt.Sprintf("la categoría %q necesita letras o números.", *row.Category)
	}
	slog.ErrorContext(ctx, "storing an imported row failed", "sku", row.SKU, "err", err)
	return "no pudimos guardar esta fila. Volvé a subir el archivo."
}

const maxImportBytes = 32 << 20

func readStored(ctx context.Context, storagePath string) ([]byte, error) {
	file, err := storage.ReadStream(ctx, storagePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readImportBytes(file, maxImportBytes)
}

func readImportBytes(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds the 32 MiB import limit")
	}
	return data, nil
}

// applyImportChunk writes one chunk of rows after the importedBefore ones and
// records the new count with them, so the stored import never claims fewer
// rows than the catalog holds. A retried job starts over, hence the max.
func applyImportChunk(ctx context.Context, imp models.CatalogImport, importedBefore int64, rows []spreadsheet.Row) (int64, []spreadsheet.RowError, error) {
	var imported int64
	var errs []spreadsheet.RowError
	err := models.WithWorkspaceAdminByMemberID(ctx, imp.ImportedByMemberID, imp.WorkspaceID, func(tx context.Context, _ models.WorkspaceMember) error {
		categoryNames := make([]string, 0, len(rows))
		skus := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.Category != nil {
				categoryNames = append(categoryNames, *row.Category)
			}
			skus = append(skus, row.SKU)
		}
		batch, err := catalogwrite.New(imp.WorkspaceID).NewBatch(tx, imp.PriceListID, categoryNames, skus)
		if err != nil {
			return err
		}
		applied, rowErrs, err := batch.ApplyRows(tx, writerRows(rows))
		if err != nil {
			return err
		}
		imported = int64(applied)
		errs = rejections(ctx, rows, rowErrs)
		_, err = model.Query[models.CatalogImport]().WhereEq("id", imp.ID).
			Update(tx, db.Values{"imported_rows": db.Raw("max(imported_rows, ?)", importedBefore+imported)})
		return err
	})
	if errors.Is(err, models.ErrMemberNotActive) || errors.Is(err, models.ErrMemberNotAdmin) {
		return 0, nil, errImporterNotAdmin
	}
	if err != nil {
		return 0, nil, err
	}
	return imported, errs, nil
}

// writerRows is what the catalog writer is asked to do with rows of a file,
// both to review them and to import them.
func writerRows(rows []spreadsheet.Row) []catalogwrite.Row {
	out := make([]catalogwrite.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, catalogwrite.Row{
			Category: row.Category,
			Patch: catalogwrite.ProductPatch{
				SKU: row.SKU, Name: row.Name, Description: row.Description,
				StockStatus: stockStatusPtr(row.StockStatus), Active: row.Active,
			},
			Tier: catalogwrite.TierInput{
				Label: row.TierLabel, UnitsPerPack: row.UnitsPerPack, MinPacks: row.MinPacks,
			},
			PriceCents: row.PriceCents, PackPriceCents: row.PackPriceCents,
		})
	}
	return out
}

// rejections words the rows the catalog writer refused.
func rejections(ctx context.Context, rows []spreadsheet.Row, refused []catalogwrite.RowError) []spreadsheet.RowError {
	var out []spreadsheet.RowError
	for _, rowErr := range refused {
		row := rows[rowErr.Index]
		out = append(out, spreadsheet.RowError{Row: row.Row, SKU: row.SKU, Message: rowMessage(ctx, row, rowErr.Err)})
	}
	return out
}

func stockStatusPtr(status *string) *models.StockStatus {
	if status == nil {
		return nil
	}
	value := models.StockStatus(*status)
	return &value
}
