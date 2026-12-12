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

// ImportCatalog reads one stored spreadsheet (CSV or XLSX) and applies it to
// the catalog. Existing SKUs update in place, so shared catalog links keep
// pointing at the same products. Each row runs in its own transaction: a bad
// row is recorded on the import and never aborts the valid rows.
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
	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("id", imp.ImportedByMemberID).WhereEq("workspace_id", imp.WorkspaceID).
		WhereEq("active", true).First(ctx)
	if err != nil {
		return fail("the importer is no longer an active member of this workspace")
	}
	if !member.IsAdmin() {
		return fail("the importer is no longer an admin of this workspace")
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
	raw, err := spreadsheetRows(data, imp.StoragePath)
	if err != nil {
		return fail(err.Error())
	}
	rows, errs, err := catalog.ParseImportRows(raw)
	if err != nil {
		return fail(err.Error())
	}

	imp.Status = models.ImportRunning
	if err := updateImport(ctx, &imp, db.Values{"status": imp.Status}); err != nil {
		return err
	}
	imported := int64(0)
	for _, row := range rows {
		if err := applyImportRow(ctx, imp.WorkspaceID, list.ID, imp.ImportedByMemberID, row); err != nil {
			if errors.Is(err, errImporterNotAdmin) {
				return fail("the importer is no longer an active admin of this workspace")
			}
			errs = append(errs, catalog.RowError{Row: row.Row, SKU: row.SKU, Message: err.Error()})
			continue
		}
		imported++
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

func spreadsheetRows(data []byte, storagePath string) ([][]string, error) {
	if strings.EqualFold(path.Ext(storagePath), ".xlsx") {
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
	return catalog.ReadCSVRows(bytes.NewReader(data))
}

// applyImportRow writes one spreadsheet row in its own transaction. The
// transaction takes the same workspace row lock admin.Write takes, then
// re-checks the importer is still an active admin inside it, so a
// demotion that landed after the import was queued refuses the row —
// and, via errImporterNotAdmin, the whole import.
func applyImportRow(ctx context.Context, workspaceID, priceListID, importedByMemberID int64, row catalog.ImportRow) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		if _, err := model.Query[models.Workspace]().LockForUpdate().Find(tx, workspaceID); err != nil {
			return err
		}
		member, err := model.Query[models.WorkspaceMember]().
			WhereEq("id", importedByMemberID).WhereEq("workspace_id", workspaceID).
			WhereEq("active", true).First(tx)
		if db.IsNotFound(err) || (err == nil && !member.IsAdmin()) {
			return errImporterNotAdmin
		}
		if err != nil {
			return err
		}
		writes := catalogwrite.New(workspaceID)
		var categoryID *int64
		if row.Category != nil {
			category, err := writes.EnsureCategory(tx, *row.Category)
			if err != nil {
				return err
			}
			categoryID = &category.ID
		}
		product, err := writes.UpsertProduct(tx, catalogwrite.ProductPatch{
			SKU: row.SKU, Name: row.Name, CategoryID: categoryID,
			Description: row.Description, StockStatus: stockStatusPtr(row.StockStatus), Active: row.Active,
		})
		if err != nil {
			return err
		}
		tier, err := writes.UpsertTier(tx, product, catalogwrite.TierInput{
			Label: row.TierLabel, UnitsPerPack: row.UnitsPerPack, MinPacks: row.MinPacks,
		})
		if err != nil {
			return err
		}
		if row.PriceCents == nil {
			return nil
		}
		return writes.SetPrice(tx, priceListID, tier.ID, row.PriceCents)
	})
}

func stockStatusPtr(status *string) *models.StockStatus {
	if status == nil {
		return nil
	}
	value := models.StockStatus(*status)
	return &value
}
