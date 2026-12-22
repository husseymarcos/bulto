package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"golang.org/x/text/encoding/charmap"

	"app/catalogwrite"
	"app/internal/catalog"
	"app/models"
)

// errImporterNotAdmin aborts the whole import when the member who queued
// it is no longer an active admin of the workspace.
var errImporterNotAdmin = errors.New("jobs: importer is no longer an active admin of this workspace")

// importChunkSize bounds how many rows one chunk transaction applies
// before committing and re-checking the importer's admin membership.
const importChunkSize = 1000

// ImportCatalog reads one stored spreadsheet (CSV or XLSX) and applies it to
// the catalog. Existing SKUs update in place, so shared catalog links keep
// pointing at the same products. Rows run in bounded chunks, and a bad
// row is recorded on the import and never aborts the valid rows.
type ImportCatalog struct {
	ImportID int64
}

func (ImportCatalog) JobName() string { return "import-catalog" }

func (j ImportCatalog) Handle(ctx context.Context) error {
	imp, err := model.Find[models.CatalogImport](ctx, j.ImportID)
	if err != nil {
		return err
	}
	fail := func(message string) error {
		imp.Status = models.ImportFailed
		imp.Errors = db.NewJSON([]catalog.RowError{{Message: message}})
		_ = updateImport(ctx, &imp, db.Values{
			"status": imp.Status, "errors_json": imp.Errors, "failed_rows": imp.TotalRows,
		})
		return nil
	}
	if _, err := models.RequireActiveAdminByMemberID(ctx, imp.ImportedByMemberID, imp.WorkspaceID); err != nil {
		if errors.Is(err, models.ErrMemberNotActive) || errors.Is(err, models.ErrMemberNotAdmin) {
			return fail("the importer is no longer an active admin of this workspace")
		}
		return err
	}
	listed, err := model.Query[models.PriceList]().
		WhereEq("id", imp.PriceListID).WhereEq("workspace_id", imp.WorkspaceID).Exists(ctx)
	if err != nil {
		return err
	}
	if !listed {
		return fail("the target price list is not part of this workspace")
	}

	data, err := readStored(ctx, imp.StoragePath)
	if err != nil {
		return fail(fmt.Sprintf("could not read the uploaded file: %v", err))
	}
	rows, errs, err := parseStoredImport(data, imp.StoragePath)
	if err != nil {
		return fail(err.Error())
	}

	imp.Status = models.ImportRunning
	if err := updateImport(ctx, &imp, db.Values{"status": imp.Status}); err != nil {
		return err
	}
	imported := int64(0)
	for start := 0; start < len(rows); start += importChunkSize {
		end := min(start+importChunkSize, len(rows))
		count, chunkErrs, err := applyImportChunk(ctx, imp, imported, rows[start:end])
		if errors.Is(err, errImporterNotAdmin) {
			return fail("the importer is no longer an active admin of this workspace")
		}
		if err != nil {
			return err
		}
		imported += count
		errs = append(errs, chunkErrs...)
	}
	failed := int64(len(errs))
	imp.Status = models.ImportCompleted
	imp.TotalRows = imported + failed
	imp.ImportedRows = imported
	imp.FailedRows = failed
	imp.Errors = db.NewJSON(errs)
	err = updateImport(ctx, &imp, db.Values{
		"status": imp.Status, "total_rows": imp.TotalRows,
		"imported_rows": imp.ImportedRows, "failed_rows": imp.FailedRows,
		"errors_json": imp.Errors,
	})
	return err
}

func updateImport(ctx context.Context, imp *models.CatalogImport, values db.Values) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		_, err := model.Query[models.CatalogImport]().WhereEq("id", imp.ID).Update(tx, values)
		return err
	})
}

func readStored(ctx context.Context, storagePath string) ([]byte, error) {
	file, err := storage.ReadStream(ctx, storagePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 32<<20 {
		return nil, fmt.Errorf("file exceeds the 32 MiB import limit")
	}
	return data, nil
}

// parseStoredImport parses one stored spreadsheet into import rows. CSV
// goes through catalog.ParseImportCSV (one pass, no intermediate cells);
// XLSX streams rows directly from the zip/XML worksheet into ImportRowParser.
func parseStoredImport(data []byte, storagePath string) ([]catalog.ImportRow, []catalog.RowError, error) {
	if strings.EqualFold(path.Ext(storagePath), ".xlsx") {
		return parseXLSXStream(data)
	}
	// Excel on Windows saves CSV as Windows-1252 unless asked for UTF-8.
	if !utf8.Valid(data) {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return nil, nil, err
		}
		data = decoded
	}
	return catalog.ParseImportCSV(data)
}

// applyImportChunk writes one chunk of rows after the importedBefore ones and
// records the new count with them, so the stored import never claims fewer
// rows than the catalog holds.
func applyImportChunk(ctx context.Context, imp models.CatalogImport, importedBefore int64, rows []catalog.ImportRow) (int64, []catalog.RowError, error) {
	var imported int64
	var errs []catalog.RowError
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
		wrows := make([]catalogwrite.Row, 0, len(rows))
		for _, row := range rows {
			wrows = append(wrows, catalogwrite.Row{
				Category: row.Category,
				Patch: catalogwrite.ProductPatch{
					SKU: row.SKU, Name: row.Name, Description: row.Description,
					StockStatus: stockStatusPtr(row.StockStatus), Active: row.Active,
				},
				Tier: catalogwrite.TierInput{
					Label: row.TierLabel, UnitsPerPack: row.UnitsPerPack, MinPacks: row.MinPacks,
				},
				PriceCents: row.PriceCents,
			})
		}
		applied, rowErrs, err := batch.ApplyRows(tx, wrows)
		if err != nil {
			return err
		}
		imported = int64(applied)
		for _, rowErr := range rowErrs {
			row := rows[rowErr.Index]
			errs = append(errs, catalog.RowError{Row: row.Row, SKU: row.SKU, Message: rowErr.Err.Error()})
		}
		_, err = model.Query[models.CatalogImport]().WhereEq("id", imp.ID).
			Update(tx, db.Values{"imported_rows": importedBefore + imported})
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

func stockStatusPtr(status *string) *models.StockStatus {
	if status == nil {
		return nil
	}
	value := models.StockStatus(*status)
	return &value
}
