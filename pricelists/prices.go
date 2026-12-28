package pricelists

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	pricing "app/internal/catalog"
	"app/models"
)

// Default returns this workspace's default price list, or the model's
// not-found error when it has none yet.
func (s Service) Default(ctx context.Context) (models.PriceList, error) {
	return s.scoped().WhereEq("is_default", true).First(ctx)
}

// EnsureDefault returns the workspace's default price list, creating
// the general one ("Lista general", prices shown, in the given
// currency) when it has none yet.
func (s Service) EnsureDefault(ctx context.Context, currency models.Currency) (models.PriceList, error) {
	list, err := s.Default(ctx)
	if err == nil {
		return list, nil
	}
	if !db.IsNotFound(err) {
		return models.PriceList{}, err
	}
	return s.Create(ctx, Input{
		Name: "Lista general", Currency: currency, ShowPrices: true, IsDefault: true,
	})
}

// priceRow is the three columns Prices reads from price_list_items.
// Projecting only them keeps full-row mapping (timestamps included)
// off the bulk resolution path.
type priceRow struct {
	PackagingTierID int64  `db:"packaging_tier_id"`
	UnitPriceCents  int64  `db:"unit_price_cents"`
	PackPriceCents  *int64 `db:"pack_price_cents"`
}

// pricesScanAbove is the request size where Prices stops binding one
// parameter per tier and scans the list's items through the
// (price_list_id, packaging_tier_id) index, filtering in Go. Past
// roughly a thousand tiers, binding and preparing that many
// parameters costs more than the scan.
const pricesScanAbove = 1024

// Prices is the per-unit cents of each requested tier that has a price in the
// list. Tiers without a price and tiers of other lists or workspaces are absent
// from the result.
func (s Service) Prices(ctx context.Context, listID int64, tierIDs []int64) (map[int64]int64, error) {
	stored, err := s.tierPrices(ctx, listID, tierIDs)
	if err != nil {
		return nil, err
	}
	units := make(map[int64]int64, len(stored))
	for tierID, price := range stored {
		units[tierID] = price.UnitCents
	}
	return units, nil
}

// tierPrices is the one projection of "the price of a tier in a list", in a
// single workspace-scoped query. An empty request answers an empty map without
// querying.
func (s Service) tierPrices(ctx context.Context, listID int64, tierIDs []int64) (map[int64]pricing.TierPrice, error) {
	prices := make(map[int64]pricing.TierPrice, len(tierIDs))
	if len(tierIDs) == 0 {
		return prices, nil
	}
	query := db.Table("price_list_items").
		Select("packaging_tier_id", "unit_price_cents", "pack_price_cents").
		WhereEq("workspace_id", s.workspaceID).
		WhereEq("price_list_id", listID)
	if len(tierIDs) > pricesScanAbove {
		want := make(map[int64]bool, len(tierIDs))
		for _, id := range tierIDs {
			want[id] = true
		}
		items, err := query.Get[priceRow](ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if want[item.PackagingTierID] {
				prices[item.PackagingTierID] = pricing.TierPrice{UnitCents: item.UnitPriceCents, PackCents: item.PackPriceCents}
			}
		}
		return prices, nil
	}
	items, err := query.WhereIn("packaging_tier_id", tierIDs).Get[priceRow](ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		prices[item.PackagingTierID] = pricing.TierPrice{UnitCents: item.UnitPriceCents, PackCents: item.PackPriceCents}
	}
	return prices, nil
}

// DefaultPrices is Prices for the workspace's default list. A
// workspace with no default yet reads as no prices, not an error.
func (s Service) DefaultPrices(ctx context.Context, tierIDs []int64) (map[int64]int64, error) {
	list, err := s.Default(ctx)
	if db.IsNotFound(err) {
		return map[int64]int64{}, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Prices(ctx, list.ID, tierIDs)
}

// TierPrice is one packaging tier as the price editor shows it, with
// its stored price as a decimal string (nil when the list has no
// price for the tier).
type TierPrice struct {
	ID             int64   `json:"id"`
	Label          string  `json:"label"`
	UnitsPerPack   int64   `json:"units_per_pack"`
	UnitPriceCents *string `json:"unit_price_cents"`
	PackPriceCents *string `json:"pack_price_cents"`
}

// tierPriceRow is the six columns ProductPrices reads from
// packaging_tiers left-joined to price_list_items, projected the same
// way as priceRow.
type tierPriceRow struct {
	ID             int64  `db:"id"`
	ProductID      int64  `db:"product_id"`
	Label          string `db:"label"`
	UnitsPerPack   int64  `db:"units_per_pack"`
	UnitPriceCents *int64 `db:"unit_price_cents"`
	PackPriceCents *int64 `db:"pack_price_cents"`
}

// ProductPrices groups one page of products' tiers by product, each
// priced from the list. Products without tiers are absent from the result.
func (s Service) ProductPrices(ctx context.Context, listID int64, productIDs []int64) (map[int64][]TierPrice, error) {
	out := make(map[int64][]TierPrice, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	tiers, err := db.Table("packaging_tiers").
		Select(
			"packaging_tiers.id",
			"packaging_tiers.product_id",
			"packaging_tiers.label",
			"packaging_tiers.units_per_pack",
			"price_list_items.unit_price_cents",
			"price_list_items.pack_price_cents",
		).
		LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
				WhereEq("price_list_items.workspace_id", s.workspaceID).
				WhereEq("price_list_items.price_list_id", listID)
		}).
		WhereEq("packaging_tiers.workspace_id", s.workspaceID).
		WhereIn("packaging_tiers.product_id", productIDs).
		OrderBy("packaging_tiers.sort_order").
		OrderBy("packaging_tiers.id").
		Get[tierPriceRow](ctx)
	if err != nil {
		return nil, err
	}
	for _, tier := range tiers {
		row := TierPrice{ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack}
		if tier.UnitPriceCents != nil {
			unit := strconv.FormatInt(*tier.UnitPriceCents, 10)
			row.UnitPriceCents = &unit
			if tier.PackPriceCents != nil {
				pack := strconv.FormatInt(*tier.PackPriceCents, 10)
				row.PackPriceCents = &pack
			}
		}
		out[tier.ProductID] = append(out[tier.ProductID], row)
	}
	return out, nil
}

// listTierPriceRow is one folded row of ListAndProductPrices: every
// price_lists column (l_) plus the tier (t_) and item (i_) columns of
// one of the page's tiers, null when no tier of the page matches.
type listTierPriceRow struct {
	LID          int64           `db:"l_id"`
	LWorkspaceID int64           `db:"l_workspace_id"`
	LName        string          `db:"l_name"`
	LCurrency    models.Currency `db:"l_currency"`
	LShowPrices  bool            `db:"l_show_prices"`
	LIsDefault   bool            `db:"l_is_default"`
	LCreatedAt   time.Time       `db:"l_created_at"`
	LUpdatedAt   time.Time       `db:"l_updated_at"`

	TID           *int64  `db:"t_id"`
	TProductID    *int64  `db:"t_product_id"`
	TLabel        *string `db:"t_label"`
	TUnitsPerPack *int64  `db:"t_units_per_pack"`

	IUnitPriceCents *int64 `db:"i_unit_price_cents"`
	IPackPriceCents *int64 `db:"i_pack_price_cents"`
}

// ListAndProductPrices is ProductPrices plus the list itself, in one
// trip: the page's tiers and their prices ride the price_lists row
// instead of following it. The tier and item conditions sit in the
// JOINs' ON clauses, never in WHERE, so a page whose products have
// no tiers still returns the list row (and no prices) instead of
// looking like a missing list; zero rows means no such list in this
// workspace. An empty page loads the list alone, with no IN ()
// query. Items are unique per list and tier, so the joins cannot
// multiply rows.
func (s Service) ListAndProductPrices(ctx context.Context, listID int64, productIDs []int64) (models.PriceList, map[int64][]TierPrice, error) {
	out := make(map[int64][]TierPrice, len(productIDs))
	if len(productIDs) == 0 {
		list, err := s.scoped().WhereEq("id", listID).First(ctx)
		if err != nil {
			return models.PriceList{}, nil, err
		}
		return list, out, nil
	}
	rows, err := db.Table("price_lists").
		LeftJoinOn("packaging_tiers", func(q *db.Query) *db.Query {
			return q.WhereEq("packaging_tiers.workspace_id", s.workspaceID).
				WhereIn("packaging_tiers.product_id", productIDs)
		}).
		LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
				WhereEq("price_list_items.workspace_id", s.workspaceID).
				WhereEq("price_list_items.price_list_id", listID)
		}).
		WhereEq("price_lists.id", listID).
		WhereEq("price_lists.workspace_id", s.workspaceID).
		Select("price_lists.id as l_id", "price_lists.workspace_id as l_workspace_id", "price_lists.name as l_name",
			"price_lists.currency as l_currency", "price_lists.show_prices as l_show_prices",
			"price_lists.is_default as l_is_default", "price_lists.created_at as l_created_at",
			"price_lists.updated_at as l_updated_at",
			"packaging_tiers.id as t_id", "packaging_tiers.product_id as t_product_id",
			"packaging_tiers.label as t_label", "packaging_tiers.units_per_pack as t_units_per_pack",
			"price_list_items.unit_price_cents as i_unit_price_cents",
			"price_list_items.pack_price_cents as i_pack_price_cents").
		OrderBy("packaging_tiers.sort_order").
		OrderBy("packaging_tiers.id").
		Get[listTierPriceRow](ctx)
	if err != nil {
		return models.PriceList{}, nil, err
	}
	if len(rows) == 0 {
		return models.PriceList{}, nil, &db.NotFoundError{Table: "price_lists"}
	}
	first := rows[0]
	list := models.PriceList{
		ID: first.LID, WorkspaceID: first.LWorkspaceID, Name: first.LName, Currency: first.LCurrency,
		ShowPrices: first.LShowPrices, IsDefault: first.LIsDefault,
		CreatedAt: first.LCreatedAt, UpdatedAt: first.LUpdatedAt,
	}
	for _, tier := range rows {
		if tier.TID == nil {
			continue
		}
		row := TierPrice{ID: *tier.TID, Label: *tier.TLabel, UnitsPerPack: *tier.TUnitsPerPack}
		if tier.IUnitPriceCents != nil {
			unit := strconv.FormatInt(*tier.IUnitPriceCents, 10)
			row.UnitPriceCents = &unit
			if tier.IPackPriceCents != nil {
				pack := strconv.FormatInt(*tier.IPackPriceCents, 10)
				row.PackPriceCents = &pack
			}
		}
		out[*tier.TProductID] = append(out[*tier.TProductID], row)
	}
	return list, out, nil
}

// SetPrice stores one tier's price in one list, in minor units per unit. A nil
// price clears the tier's price in the list (deleting its item, or doing
// nothing when there is none). Amounts must pass ValidateCents; the list and
// the tier must belong to this workspace.
func (s Service) SetPrice(ctx context.Context, listID, tierID int64, cents *int64) error {
	if cents == nil {
		return s.store(ctx, listID, tierID, func(models.PackagingTier) *pricing.TierPrice { return nil })
	}
	if err := ValidateCents(*cents); err != nil {
		return err
	}
	return s.store(ctx, listID, tierID, func(models.PackagingTier) *pricing.TierPrice {
		price := pricing.PerUnit(*cents)
		return &price
	})
}

// SetPriceForTier is SetPrice when the caller has already loaded list and tier
// inside the current workspace write transaction, avoiding duplicate lookups.
func (s Service) SetPriceForTier(ctx context.Context, list models.PriceList, tier models.PackagingTier, cents *int64) error {
	if cents == nil {
		return s.storeLoaded(ctx, list, tier, nil)
	}
	if err := ValidateCents(*cents); err != nil {
		return err
	}
	price := pricing.PerUnit(*cents)
	return s.storeLoaded(ctx, list, tier, &price)
}

// SetPackPrice is SetPrice for a closed price: what one whole pack costs,
// kept to the cent however many units it holds.
func (s Service) SetPackPrice(ctx context.Context, listID, tierID, cents int64) error {
	if err := ValidateCents(cents); err != nil {
		return err
	}
	return s.store(ctx, listID, tierID, func(tier models.PackagingTier) *pricing.TierPrice {
		price := pricing.PerPack(cents, tier.UnitsPerPack)
		return &price
	})
}

// SetPackPriceForTier is SetPackPrice when the caller has already loaded list
// and tier inside the current workspace write transaction, avoiding duplicate
// lookups.
func (s Service) SetPackPriceForTier(ctx context.Context, list models.PriceList, tier models.PackagingTier, cents int64) error {
	if err := ValidateCents(cents); err != nil {
		return err
	}
	price := pricing.PerPack(cents, tier.UnitsPerPack)
	return s.storeLoaded(ctx, list, tier, &price)
}

func (s Service) store(ctx context.Context, listID, tierID int64, priceFor func(models.PackagingTier) *pricing.TierPrice) error {
	list, err := s.scoped().WhereEq("id", listID).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return ErrListNotFound
		}
		return err
	}
	tier, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("id", tierID).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return ErrTierNotFound
		}
		return err
	}
	return s.storeLoaded(ctx, list, tier, priceFor(tier))
}

func (s Service) storeLoaded(ctx context.Context, list models.PriceList, tier models.PackagingTier, price *pricing.TierPrice) error {
	if list.ID == 0 || list.WorkspaceID != s.workspaceID {
		return ErrListNotFound
	}
	if tier.ID == 0 || tier.WorkspaceID != s.workspaceID {
		return ErrTierNotFound
	}
	if price == nil {
		_, err := s.scopedItems().
			WhereEq("price_list_id", list.ID).WhereEq("packaging_tier_id", tier.ID).Delete(ctx)
		return err
	}

	// The unique key excludes workspace_id. A conflicting row must still
	// belong to this workspace before we can change its price.
	now := time.Now().UTC()
	result, err := db.Exec(ctx, `INSERT INTO price_list_items
		(workspace_id, price_list_id, packaging_tier_id, unit_price_cents, pack_price_cents, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (price_list_id, packaging_tier_id) DO UPDATE SET
			unit_price_cents = excluded.unit_price_cents,
			pack_price_cents = excluded.pack_price_cents,
			updated_at = excluded.updated_at
		WHERE price_list_items.workspace_id = excluded.workspace_id`,
		s.workspaceID, list.ID, tier.ID, price.UnitCents, price.PackCents, now, now)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrListNotFound
	}
	return err
}
