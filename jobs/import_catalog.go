package jobs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/internal/catalog"
	"app/models"
)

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
	_ = member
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
		if err := applyImportRow(ctx, imp.WorkspaceID, list.ID, row); err != nil {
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

func applyImportRow(ctx context.Context, workspaceID, priceListID int64, row catalog.ImportRow) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		categoryID, err := categoryFor(tx, workspaceID, row)
		if err != nil {
			return err
		}
		product, err := productFor(tx, workspaceID, row, categoryID)
		if err != nil {
			return err
		}
		tier, err := tierFor(tx, workspaceID, product, row)
		if err != nil {
			return err
		}
		if row.PriceCents == nil {
			return nil
		}
		return priceFor(tx, workspaceID, priceListID, tier, *row.PriceCents)
	})
}

func categoryFor(ctx context.Context, workspaceID int64, row catalog.ImportRow) (*int64, error) {
	if row.Category == nil {
		return nil, nil
	}
	slug := slugify(*row.Category)
	if slug == "" {
		return nil, fmt.Errorf("category %q has no usable name", *row.Category)
	}
	category, err := model.Query[models.Category]().
		WhereEq("workspace_id", workspaceID).WhereEq("slug", slug).First(ctx)
	if err == nil {
		return &category.ID, nil
	}
	if !db.IsNotFound(err) {
		return nil, err
	}
	category = models.Category{WorkspaceID: workspaceID, Name: strings.TrimSpace(*row.Category), Slug: slug}
	if err := model.Create(ctx, &category); err != nil {
		return nil, err
	}
	return &category.ID, nil
}

func productFor(ctx context.Context, workspaceID int64, row catalog.ImportRow, categoryID *int64) (models.Product, error) {
	product, err := model.Query[models.Product]().
		WhereEq("workspace_id", workspaceID).WhereEq("sku", row.SKU).First(ctx)
	if err == nil {
		values := db.Values{"name": row.Name}
		if row.Description != nil {
			values["description"] = row.Description
		}
		if categoryID != nil {
			values["category_id"] = categoryID
		}
		if row.StockStatus != nil {
			values["stock_status"] = models.StockStatus(*row.StockStatus)
		}
		if row.Active != nil {
			values["active"] = row.Active
		}
		if err := model.Update(ctx, &product, values); err != nil {
			return product, err
		}
		return product, nil
	}
	if !db.IsNotFound(err) {
		return product, err
	}
	product = models.Product{
		WorkspaceID: workspaceID, CategoryID: categoryID, SKU: row.SKU, Name: row.Name,
		Description: row.Description, StockStatus: models.InStock, Active: true,
	}
	if row.StockStatus != nil {
		product.StockStatus = models.StockStatus(*row.StockStatus)
	}
	if row.Active != nil {
		product.Active = *row.Active
	}
	if err := model.Create(ctx, &product); err != nil {
		return product, err
	}
	return product, nil
}

func tierFor(ctx context.Context, workspaceID int64, product models.Product, row catalog.ImportRow) (models.PackagingTier, error) {
	tier, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", workspaceID).WhereEq("product_id", product.ID).
		WhereEq("label", row.TierLabel).First(ctx)
	if err == nil {
		err = model.Update(ctx, &tier, db.Values{
			"units_per_pack": row.UnitsPerPack, "min_packs": row.MinPacks,
		})
		return tier, err
	}
	if !db.IsNotFound(err) {
		return tier, err
	}
	count, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", workspaceID).WhereEq("product_id", product.ID).Count(ctx)
	if err != nil {
		return tier, err
	}
	tier = models.PackagingTier{
		WorkspaceID: workspaceID, ProductID: product.ID, Label: row.TierLabel,
		UnitsPerPack: row.UnitsPerPack, MinPacks: row.MinPacks, SortOrder: int64(count),
	}
	if err := model.Create(ctx, &tier); err != nil {
		return tier, err
	}
	return tier, nil
}

func priceFor(ctx context.Context, workspaceID, priceListID int64, tier models.PackagingTier, cents int64) error {
	item, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", workspaceID).WhereEq("price_list_id", priceListID).
		WhereEq("packaging_tier_id", tier.ID).First(ctx)
	if err == nil {
		err = model.Update(ctx, &item, db.Values{"unit_price_cents": cents})
		return err
	}
	if !db.IsNotFound(err) {
		return err
	}
	item = models.PriceListItem{
		WorkspaceID: workspaceID, PriceListID: priceListID,
		PackagingTierID: tier.ID, UnitPriceCents: cents,
	}
	return model.Create(ctx, &item)
}

var slugAccents = map[rune]rune{
	'à': 'a', 'á': 'a', 'â': 'a', 'ä': 'a', 'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e',
	'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i', 'ò': 'o', 'ó': 'o', 'ô': 'o', 'ö': 'o',
	'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u', 'ñ': 'n', 'ç': 'c',
}

func slugify(name string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if folded, ok := slugAccents[r]; ok {
			r = folded
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash:
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
