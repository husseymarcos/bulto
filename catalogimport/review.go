package catalogimport

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/internal/catalog"
	"app/internal/spreadsheet"
	"app/models"
)

// ErrReviewGone reports a review somebody already confirmed or discarded.
var ErrReviewGone = errors.New("catalogimport: the review was already confirmed or discarded")

// maxListed caps each list of a Summary. Its count is always complete.
const maxListed = 200

// Summary is what importing a reviewed file would change, compared with the
// catalog as it is right now.
type Summary struct {
	Products     int                          `json:"products"`
	NewProducts  int                          `json:"new_products"`
	NewPrices    int                          `json:"new_prices"`
	PriceChanges Listed[PriceChange]          `json:"price_changes"`
	Missing      Listed[Named]                `json:"missing"`
	Inactive     Listed[Named]                `json:"inactive"`
	Rejected     Listed[spreadsheet.RowError] `json:"rejected"`
}

// Listed is a count with its first rows.
type Listed[T any] struct {
	Count int `json:"count"`
	Rows  []T `json:"rows"`
}

func listed[T any](rows []T) Listed[T] {
	if rows == nil {
		rows = []T{}
	}
	return Listed[T]{Count: len(rows), Rows: rows[:min(len(rows), maxListed)]}
}

// Named is a product as the review lists it.
type Named struct {
	SKU  string `json:"sku"`
	Name string `json:"name"`
}

// PriceChange is one presentation of a stored product that would cost
// something else. Permille is how much its unit price moves.
type PriceChange struct {
	Named
	Tier     string `json:"tier"`
	From     Price  `json:"from"`
	To       Price  `json:"to"`
	Permille int64  `json:"permille"`
}

// Price is a presentation's price: per unit, and for the whole pack when that
// price is closed.
type Price struct {
	UnitsPerPack   int64  `json:"units_per_pack"`
	UnitPriceCents int64  `json:"unit_price_cents,string"`
	PackPriceCents *int64 `json:"pack_price_cents,string"`
}

func (p Price) equal(q Price) bool {
	if p.UnitsPerPack != q.UnitsPerPack || p.UnitPriceCents != q.UnitPriceCents {
		return false
	}
	if p.PackPriceCents == nil || q.PackPriceCents == nil {
		return p.PackPriceCents == q.PackPriceCents
	}
	return *p.PackPriceCents == *q.PackPriceCents
}

// Upload stores a price list for review, in place of any other this member
// left without confirming. A file with nothing to read answers a
// *spreadsheet.FileError. The caller has checked the list belongs to the
// member's workspace.
func Upload(r *web.Request, member models.WorkspaceMember, priceListID int64, file *web.Upload) (models.ImportReview, error) {
	storagePath, err := storeUpload(r, member, file)
	if err != nil {
		return models.ImportReview{}, err
	}
	review := models.ImportReview{
		WorkspaceID: member.WorkspaceID, PriceListID: priceListID, UploadedByMemberID: member.ID,
		Filename: file.Name, StoragePath: storagePath,
	}
	if _, _, err := read(r, storagePath); err != nil {
		_ = storage.Delete(r, storagePath)
		return models.ImportReview{}, err
	}
	previous, err := model.Query[models.ImportReview]().
		WhereEq("workspace_id", member.WorkspaceID).WhereEq("uploaded_by_member_id", member.ID).Get(r)
	if err != nil {
		return models.ImportReview{}, err
	}
	if err := model.Create(r, &review); err != nil {
		_ = storage.Delete(r, storagePath)
		return models.ImportReview{}, err
	}
	for _, old := range previous {
		if err := Discard(r, old); err != nil {
			return models.ImportReview{}, err
		}
	}
	return review, nil
}

// Discard drops a review and its file.
func Discard(ctx context.Context, review models.ImportReview) error {
	if err := model.Delete(ctx, &review); err != nil {
		return err
	}
	_ = storage.Delete(ctx, review.StoragePath)
	return nil
}

// Confirm queues the import of a reviewed file. With hideMissing, active
// products the file does not name stop showing once it is applied.
func Confirm(ctx context.Context, member models.WorkspaceMember, review models.ImportReview, hideMissing bool) error {
	return enqueue(ctx, models.CatalogImport{
		WorkspaceID: review.WorkspaceID, PriceListID: review.PriceListID, ImportedByMemberID: member.ID,
		Filename: review.Filename, StoragePath: review.StoragePath, HideMissing: hideMissing,
	}, func(ctx context.Context) error {
		// The row is the claim: of two confirmations only one deletes it.
		claimed, err := model.Query[models.ImportReview]().WhereEq("id", review.ID).Delete(ctx)
		if err == nil && claimed == 0 {
			return ErrReviewGone
		}
		return err
	})
}

// Summarize compares a reviewed file with the stored catalog. It writes nothing.
func Summarize(ctx context.Context, review models.ImportReview) (Summary, error) {
	rows, rejected, err := read(ctx, review.StoragePath)
	if err != nil {
		return Summary{}, err
	}
	products, err := storedProducts(ctx, review.WorkspaceID)
	if err != nil {
		return Summary{}, err
	}
	tiers, err := storedTiers(ctx, review.WorkspaceID, review.PriceListID)
	if err != nil {
		return Summary{}, err
	}
	bySKU := make(map[string]storedProduct, len(products))
	for _, product := range products {
		bySKU[product.SKU] = product
	}

	// A later row for the same presentation wins, as it does when importing.
	type rowKey struct{ sku, tier string }
	type sheetPrice struct {
		key   rowKey
		price Price
	}
	var order []sheetPrice
	position := map[rowKey]int{}
	names := map[string]string{}
	activates := map[string]*bool{}
	var skus []string
	for _, row := range rows {
		if _, seen := names[row.SKU]; !seen {
			skus = append(skus, row.SKU)
		}
		names[row.SKU] = row.Name
		if row.Active != nil {
			activates[row.SKU] = row.Active
		}
		price, priced := sheetRowPrice(row)
		if !priced {
			continue
		}
		key := rowKey{row.SKU, row.TierLabel}
		if at, seen := position[key]; seen {
			order[at].price = price
			continue
		}
		position[key] = len(order)
		order = append(order, sheetPrice{key, price})
	}

	summary := Summary{Products: len(skus), Rejected: listed(rejected)}
	var inactive []Named
	for _, sku := range skus {
		product, stored := bySKU[sku]
		if !stored {
			summary.NewProducts++
			continue
		}
		active := product.Active
		if activates[sku] != nil {
			active = *activates[sku]
		}
		if !active {
			inactive = append(inactive, Named{SKU: sku, Name: names[sku]})
		}
	}
	var changes []PriceChange
	for _, entry := range order {
		product, stored := bySKU[entry.key.sku]
		if !stored {
			continue
		}
		tier, stored := tiers[tierKey{product.ID, entry.key.tier}]
		if !stored || tier.UnitPriceCents == nil {
			summary.NewPrices++
			continue
		}
		from := Price{UnitsPerPack: tier.UnitsPerPack, UnitPriceCents: *tier.UnitPriceCents, PackPriceCents: tier.PackPriceCents}
		if from.equal(entry.price) {
			continue
		}
		changes = append(changes, PriceChange{
			Named: Named{SKU: entry.key.sku, Name: names[entry.key.sku]}, Tier: entry.key.tier,
			From: from, To: entry.price, Permille: permille(from.UnitPriceCents, entry.price.UnitPriceCents),
		})
	}
	// The biggest jumps first: that is where a typo in the sheet shows.
	slices.SortStableFunc(changes, func(a, b PriceChange) int {
		return cmp.Compare(max(b.Permille, -b.Permille), max(a.Permille, -a.Permille))
	})
	summary.PriceChanges = listed(changes)
	summary.Inactive = listed(inactive)
	var missing []Named
	for _, product := range missingFrom(products, rows, rejected) {
		missing = append(missing, Named{SKU: product.SKU, Name: product.Name})
	}
	summary.Missing = listed(missing)
	return summary, nil
}

func sheetRowPrice(row spreadsheet.Row) (Price, bool) {
	price := Price{UnitsPerPack: row.UnitsPerPack}
	switch {
	case row.PackPriceCents != nil:
		price.UnitPriceCents, price.PackPriceCents = catalog.ClosedPack(*row.PackPriceCents, row.UnitsPerPack)
	case row.PriceCents != nil:
		price.UnitPriceCents = *row.PriceCents
	default:
		return Price{}, false
	}
	return price, true
}

func permille(from, to int64) int64 {
	if from == 0 {
		return 1000
	}
	return (to - from) * 1000 / from
}

type storedProduct struct {
	ID     int64  `db:"id"`
	SKU    string `db:"sku"`
	Name   string `db:"name"`
	Active bool   `db:"active"`
}

func storedProducts(ctx context.Context, workspaceID int64) ([]storedProduct, error) {
	return db.Table("products").Select("id", "sku", "name", "active").
		WhereEq("workspace_id", workspaceID).OrderBy("name").OrderBy("id").Get[storedProduct](ctx)
}

type tierKey struct {
	productID int64
	label     string
}

type storedTier struct {
	ProductID      int64  `db:"product_id"`
	Label          string `db:"label"`
	UnitsPerPack   int64  `db:"units_per_pack"`
	UnitPriceCents *int64 `db:"unit_price_cents"`
	PackPriceCents *int64 `db:"pack_price_cents"`
}

func storedTiers(ctx context.Context, workspaceID, priceListID int64) (map[tierKey]storedTier, error) {
	rows, err := db.Table("packaging_tiers").
		Select("packaging_tiers.product_id", "packaging_tiers.label", "packaging_tiers.units_per_pack",
			"price_list_items.unit_price_cents", "price_list_items.pack_price_cents").
		LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
				WhereEq("price_list_items.workspace_id", workspaceID).
				WhereEq("price_list_items.price_list_id", priceListID)
		}).
		WhereEq("packaging_tiers.workspace_id", workspaceID).Get[storedTier](ctx)
	if err != nil {
		return nil, err
	}
	tiers := make(map[tierKey]storedTier, len(rows))
	for _, row := range rows {
		tiers[tierKey{row.ProductID, row.Label}] = row
	}
	return tiers, nil
}

// missingFrom is the active products a file does not name. A product whose row
// was rejected is still named.
func missingFrom(products []storedProduct, rows []spreadsheet.Row, rejected []spreadsheet.RowError) []storedProduct {
	named := make(map[string]bool, len(rows))
	for _, row := range rows {
		named[row.SKU] = true
	}
	for _, row := range rejected {
		named[row.SKU] = true
	}
	var missing []storedProduct
	for _, product := range products {
		if product.Active && !named[product.SKU] {
			missing = append(missing, product)
		}
	}
	return missing
}

// hideMissing deactivates the products missingFrom finds once the file is applied.
func hideMissing(ctx context.Context, workspaceID int64, rows []spreadsheet.Row, rejected []spreadsheet.RowError) error {
	products, err := storedProducts(ctx, workspaceID)
	if err != nil {
		return err
	}
	var ids []int64
	for _, product := range missingFrom(products, rows, rejected) {
		ids = append(ids, product.ID)
	}
	for chunk := range slices.Chunk(ids, 500) {
		if _, err := model.Query[models.Product]().WhereEq("workspace_id", workspaceID).
			WhereIn("id", chunk).Update(ctx, db.Values{"active": false}); err != nil {
			return err
		}
	}
	return nil
}

// read loads and parses a stored price list. What it cannot read is a
// *spreadsheet.FileError, worded for the wholesaler.
func read(ctx context.Context, storagePath string) ([]spreadsheet.Row, []spreadsheet.RowError, error) {
	data, err := readStored(ctx, storagePath)
	if err != nil {
		slog.ErrorContext(ctx, "reading an uploaded price list failed", "path", storagePath, "err", err)
		return nil, nil, &spreadsheet.FileError{Message: "No pudimos leer el archivo. Volvé a subirlo.", Err: err}
	}
	return spreadsheet.Read(storagePath, data)
}

func storeUpload(r *web.Request, member models.WorkspaceMember, file *web.Upload) (string, error) {
	return file.Store(r, storage.From(r), fmt.Sprintf("imports/%d", member.WorkspaceID))
}
