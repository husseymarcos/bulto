package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/catalogwrite"
	"app/internal/catalog"
	"app/models"
)

// errImporterNotAdmin aborts the whole import when the member who queued
// it is no longer an active admin of the workspace.
var errImporterNotAdmin = errors.New("jobs: importer is no longer an active admin of this workspace")

// importChunkSize bounds how many rows one chunk transaction applies
// before committing and re-checking the importer's admin membership.
const importChunkSize = 250

// ImportCatalog reads one stored spreadsheet (CSV or XLSX) and applies it to
// the catalog. Existing SKUs update in place, so shared catalog links keep
// pointing at the same products. Rows run in bounded chunks: one
// transaction per chunk, and catalogwrite.Batch.ApplyRows isolates each
// row in a nested transaction (savepoint), so a bad row is recorded on
// the import and never aborts the valid rows.
type ImportCatalog struct {
	ImportID int64
}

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
	list, err := model.Query[models.PriceList]().
		WhereEq("id", imp.PriceListID).WhereEq("workspace_id", imp.WorkspaceID).First(ctx)
	if err != nil {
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
		count, chunkErrs, err := applyImportChunk(ctx, imp.WorkspaceID, list.ID, imp.ImportedByMemberID, rows[start:end])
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
// XLSX keeps the excelize path into ParseImportRows.
func parseStoredImport(data []byte, storagePath string) ([]catalog.ImportRow, []catalog.RowError, error) {
	if strings.EqualFold(path.Ext(storagePath), ".xlsx") {
		raw, err := spreadsheetRows(data)
		if err != nil {
			return nil, nil, err
		}
		return catalog.ParseImportRows(raw)
	}
	return catalog.ParseImportCSV(data)
}

func spreadsheetRows(data []byte) ([][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("could not open the Excel file: %w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("the Excel file has no sheets")
	}
	return f.GetRows(sheets[0])
}

// applyImportChunk applies one bounded chunk of rows in a single
// transaction. The transaction takes the workspace row lock and
// re-checks the importer is still an active admin, then preloads the
// chunk's categories, products, tiers, and prices through
// catalogwrite.Batch and writes the rows through Batch.ApplyRows — the
// one row writer, which isolates each row's failure itself. The price
// list's workspace membership was already verified once by Handle;
// chunks trust it. A fatal error (such as a canceled context) is
// returned so Handle surfaces it instead of recording row errors.
func applyImportChunk(ctx context.Context, workspaceID, priceListID, importedByMemberID int64, rows []catalog.ImportRow) (int64, []catalog.RowError, error) {
	var imported int64
	var errs []catalog.RowError
	err := models.WithWorkspaceAdminByMemberID(ctx, importedByMemberID, workspaceID, func(tx context.Context, _ models.WorkspaceMember) error {
		categoryNames := make([]string, 0, len(rows))
		skus := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.Category != nil {
				categoryNames = append(categoryNames, *row.Category)
			}
			skus = append(skus, row.SKU)
		}
		batch, err := catalogwrite.New(workspaceID).NewBatch(tx, priceListID, categoryNames, skus)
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
		return nil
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
