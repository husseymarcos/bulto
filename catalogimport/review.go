package catalogimport

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/internal/spreadsheet"
	"app/models"
)

// ErrReviewGone reports a review somebody already confirmed or discarded.
var ErrReviewGone = errors.New("catalogimport: the review was already confirmed or discarded")

// ErrReviewChanged reports a catalog that no longer matches the summary the
// member confirmed.
var ErrReviewChanged = errors.New("catalogimport: the catalog changed since the review")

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
	// Version identifies everything above, lists in full.
	Version string `json:"version"`

	missingIDs []int64
	// sheet is the parsed file that produced this summary.
	sheet parsedSheet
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
// something else. Permille is how much its unit price moves. List is set when
// the price belongs to another list than the imported one.
type PriceChange struct {
	Named
	List     *ListName `json:"list"`
	Tier     string    `json:"tier"`
	From     Price     `json:"from"`
	To       Price     `json:"to"`
	Permille int64     `json:"permille"`
}

// ListName is a price list as the review names it.
type ListName struct {
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// Price is a presentation's price: per unit, and for the whole pack when that
// price is closed.
type Price struct {
	UnitsPerPack   int64  `json:"units_per_pack"`
	UnitPriceCents int64  `json:"unit_price_cents,string"`
	PackPriceCents *int64 `json:"pack_price_cents,string"`
}

func priceOf(p catalogwrite.PackPrice) Price {
	return Price{UnitsPerPack: p.UnitsPerPack, UnitPriceCents: p.UnitCents, PackPriceCents: p.PackCents}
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
	rows, unread, err := readSheet(r, storagePath)
	if err != nil {
		_ = storage.Delete(r, storagePath)
		return models.ImportReview{}, err
	}
	if err := model.Create(r, &review); err != nil {
		_ = storage.Delete(r, storagePath)
		return models.ImportReview{}, err
	}
	// Only a committed review warms the cache: a request that dies before
	// this leaves neither a review nor a retained sheet behind.
	cacheSheet(parsedSheet{path: storagePath, rows: rows, unread: unread})
	// Superseded reviews go in one delete, scoped to this member in this
	// workspace and excluding the review just created. Matching at delete
	// time, not from a snapshot taken before the insert, is what keeps two
	// concurrent uploads from both surviving: the second delete removes
	// the first upload's review even if it landed after the first began.
	superseded, err := db.Table("import_reviews").
		WhereEq("workspace_id", member.WorkspaceID).
		WhereEq("uploaded_by_member_id", member.ID).
		WhereNe("id", review.ID).
		DeleteReturning[[]models.ImportReview](r)
	if err != nil {
		return models.ImportReview{}, err
	}
	for _, old := range superseded {
		evictCachedSheet(old.StoragePath)
		_ = storage.Delete(r, old.StoragePath)
	}
	return review, nil
}

// Discard drops a review and its file.
func Discard(ctx context.Context, review models.ImportReview) error {
	if err := model.Delete(ctx, &review); err != nil {
		return err
	}
	evictCachedSheet(review.StoragePath)
	_ = storage.Delete(ctx, review.StoragePath)
	return nil
}

// Confirm imports a reviewed file. version is the Summary the member saw; if
// the catalog moved since, it answers ErrReviewChanged. With hideMissing, the
// products that summary listed as missing stop showing once the file is
// applied. ended is false when the import was left to the queue.
func Confirm(ctx context.Context, member models.WorkspaceMember, review models.ImportReview, version string, hideMissing bool) (ended bool, err error) {
	summary, err := Summarize(ctx, review)
	if err != nil {
		return false, err
	}
	if summary.Version != version {
		return false, ErrReviewChanged
	}
	var hidden *db.JSON[[]int64]
	if hideMissing {
		ids := db.NewJSON(summary.missingIDs)
		hidden = &ids
	}
	ended, err = run(ctx, models.CatalogImport{
		WorkspaceID: review.WorkspaceID, PriceListID: review.PriceListID, ImportedByMemberID: member.ID,
		Filename: review.Filename, StoragePath: review.StoragePath, HideProductIDs: hidden,
	}, summary.sheet, func(ctx context.Context) error {
		// The row is the claim: of two confirmations only one deletes it.
		claimed, err := model.Query[models.ImportReview]().WhereEq("id", review.ID).Delete(ctx)
		if err == nil && claimed == 0 {
			return ErrReviewGone
		}
		return err
	})
	if err == nil || errors.Is(err, ErrReviewGone) {
		// The review is spent. A queued import re-reads its file in the
		// worker, which may run in another process.
		evictCachedSheet(review.StoragePath)
	}
	return ended, err
}

// Summarize compares a reviewed file with the stored catalog. The catalog
// writer says what each row would do, as it will when the file is imported.
// It writes nothing.
func Summarize(ctx context.Context, review models.ImportReview) (Summary, error) {
	sheet, err := sheetFor(ctx, review.StoragePath)
	if err != nil {
		return Summary{}, err
	}
	rows, unread := sheet.rows, sheet.unread
	plan, err := catalogwrite.New(review.WorkspaceID).Plan(ctx, review.PriceListID, writerRows(rows))
	if err != nil {
		return Summary{}, err
	}
	missing, err := missingFrom(ctx, review.WorkspaceID, rows, unread)
	if err != nil {
		return Summary{}, err
	}

	summary := Summary{
		Products: len(plan.Products),
		sheet:    sheet,
	}
	rejected := append(slices.Clone(unread), rejections(ctx, rows, plan.Rejected)...)
	slices.SortStableFunc(rejected, func(a, b spreadsheet.RowError) int { return cmp.Compare(a.Row, b.Row) })
	summary.Rejected = listed(rejected)
	var inactive []Named
	for _, product := range plan.Products {
		switch {
		case product.New:
			summary.NewProducts++
		case !product.Active:
			inactive = append(inactive, Named{SKU: product.SKU, Name: product.Name})
		}
	}
	summary.Inactive = listed(inactive)
	var lists map[int64]ListName
	var changes []PriceChange
	for _, price := range plan.Prices {
		if price.From == nil {
			summary.NewPrices++
			continue
		}
		change := PriceChange{
			Named: Named{SKU: price.SKU, Name: price.ProductName}, Tier: price.TierLabel,
			From: priceOf(*price.From), To: priceOf(price.To),
			Permille: permille(price.From.UnitCents, price.To.UnitCents),
		}
		if price.PriceListID != review.PriceListID {
			if lists == nil {
				lists, err = listNames(ctx, review.WorkspaceID)
				if err != nil {
					return Summary{}, err
				}
			}
			list := lists[price.PriceListID]
			change.List = &list
		}
		changes = append(changes, change)
	}
	// The biggest jumps first: that is where a typo in the sheet shows.
	slices.SortStableFunc(changes, func(a, b PriceChange) int {
		return cmp.Compare(max(b.Permille, -b.Permille), max(a.Permille, -a.Permille))
	})
	summary.PriceChanges = listed(changes)
	names := make([]Named, 0, len(missing))
	for _, product := range missing {
		names = append(names, Named{SKU: product.SKU, Name: product.Name})
		summary.missingIDs = append(summary.missingIDs, product.ID)
	}
	summary.Missing = listed(names)
	seen, err := json.Marshal([]any{summary.NewProducts, summary.NewPrices, changes, summary.missingIDs, inactive, rejected})
	if err != nil {
		return Summary{}, err
	}
	summary.Version = fmt.Sprintf("%x", sha256.Sum256(seen))
	return summary, nil
}

func permille(from, to int64) int64 {
	if from == 0 {
		if to == 0 {
			return 0
		}
		return 1000
	}
	return (to - from) * 1000 / from
}

type storedPriceList struct {
	ID       int64  `db:"id"`
	Name     string `db:"name"`
	Currency string `db:"currency"`
}

func listNames(ctx context.Context, workspaceID int64) (map[int64]ListName, error) {
	lists, err := db.Table("price_lists").Select("id", "name", "currency").
		WhereEq("workspace_id", workspaceID).Get[storedPriceList](ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]ListName, len(lists))
	for _, list := range lists {
		names[list.ID] = ListName{Name: list.Name, Currency: list.Currency}
	}
	return names, nil
}

type storedProduct struct {
	ID   int64  `db:"id"`
	SKU  string `db:"sku"`
	Name string `db:"name"`
}

// missingFrom is the active products a file does not name. A product whose row
// was rejected is still named.
func missingFrom(ctx context.Context, workspaceID int64, rows []spreadsheet.Row, rejected []spreadsheet.RowError) ([]storedProduct, error) {
	active, err := db.Table("products").Select("id", "sku", "name").
		WhereEq("workspace_id", workspaceID).WhereEq("active", true).
		OrderBy("name").OrderBy("id").Get[storedProduct](ctx)
	if err != nil {
		return nil, err
	}
	named := make(map[string]bool, len(rows))
	for _, row := range rows {
		named[row.SKU] = true
	}
	for _, row := range rejected {
		named[row.SKU] = true
	}
	return slices.DeleteFunc(active, func(product storedProduct) bool { return named[product.SKU] }), nil
}

// sheetFor returns the parsed sheet for a stored path: the one carried in
// ctx when there is one, else the retained sheet of a pending review, else
// a fresh read, whose sheet pending reviews then retain. A read that fails
// is answered as before and never retained.
func sheetFor(ctx context.Context, storagePath string) (parsedSheet, error) {
	if sheet, ok := parsedSheetFrom(ctx, storagePath); ok {
		return sheet, sheet.err
	}
	if sheet, ok := cachedSheet(storagePath); ok {
		return sheet, nil
	}
	rows, unread, err := readSheet(ctx, storagePath)
	if err != nil {
		return parsedSheet{}, err
	}
	sheet := parsedSheet{path: storagePath, rows: rows, unread: unread}
	cacheSheet(sheet)
	return sheet, nil
}

var readSheet = read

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
