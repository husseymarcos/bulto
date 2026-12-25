package catalogwrite

import (
	"context"
	"slices"

	"go.laravel.com/db"

	pricing "app/internal/catalog"
	"app/models"
)

// Plan is what ApplyRows would do with some rows. Products and Prices follow
// the order the rows first name them.
type Plan struct {
	Products []PlannedProduct
	Prices   []PlannedPrice
	// Rejected is the rows that break a rule. What only the database would
	// refuse is not known until the rows are written.
	Rejected []RowError
}

// PlannedProduct is a product as the rows would leave it.
type PlannedProduct struct {
	SKU    string
	Name   string
	Active bool
	New    bool
}

// PlannedPrice is a price of a stored product that the rows would set or
// change. From is nil when the tier has no price in that list yet.
type PlannedPrice struct {
	SKU         string
	ProductName string
	TierLabel   string
	PriceListID int64
	From        *PackPrice
	To          PackPrice
}

// PackPrice is a tier's price beside the pack it buys.
type PackPrice struct {
	UnitsPerPack int64
	pricing.TierPrice
}

// Plan decides rows exactly as ApplyRows does, over the whole file at once,
// and writes nothing. A priceListID outside this workspace answers
// ErrPriceListNotFound.
func (w Writer) Plan(ctx context.Context, priceListID int64, rows []Row) (Plan, error) {
	var categories, skus []string
	for _, row := range rows {
		if row.Category != nil {
			categories = append(categories, *row.Category)
		}
		skus = append(skus, row.Patch.SKU)
	}
	batch, err := w.NewBatch(ctx, priceListID, categories, skus)
	if err != nil {
		return Plan{}, err
	}

	var plan Plan
	staged := batch.newStagedBatch(rows)
	var products []*stagedProduct
	var tiers []*stagedTier
	seenProduct, seenTier := map[*stagedProduct]bool{}, map[*stagedTier]bool{}
	for i, row := range rows {
		tier, err := staged.stageRow(row)
		if err != nil {
			plan.Rejected = append(plan.Rejected, RowError{Index: i, SKU: row.Patch.SKU, Err: err})
			continue
		}
		if product := staged.products[row.Patch.SKU]; !seenProduct[product] {
			seenProduct[product] = true
			products = append(products, product)
		}
		if !seenTier[tier] {
			seenTier[tier] = true
			tiers = append(tiers, tier)
		}
	}

	byID := make(map[int64]*stagedProduct, len(products))
	for _, product := range products {
		byID[product.ID] = product
		plan.Products = append(plan.Products, PlannedProduct{
			SKU: product.SKU, Name: product.Name, Active: product.Active, New: product.isNew,
		})
	}
	stored := make(map[int64]models.PackagingTier, len(tiers))
	for _, siblings := range batch.tiersByProductID {
		for _, tier := range siblings {
			stored[tier.ID] = tier
		}
	}
	elsewhere, err := w.closedPricesElsewhere(ctx, priceListID, staged.resized)
	if err != nil {
		return Plan{}, err
	}
	for _, tier := range tiers {
		product := byID[tier.ProductID]
		if product.isNew {
			continue
		}
		change := PlannedPrice{SKU: product.SKU, ProductName: product.Name, TierLabel: tier.Label}
		before := stored[tier.ID].UnitsPerPack
		for _, item := range elsewhere[tier.ID] {
			change.PriceListID = item.PriceListID
			change.From = &PackPrice{before, storedPrice(item)}
			change.To = PackPrice{tier.UnitsPerPack, storedPrice(item).Resized()}
			plan.Prices = append(plan.Prices, change)
		}
		after, priced := staged.prices[tier.ID]
		if !priced {
			continue
		}
		change.PriceListID, change.From = priceListID, nil
		change.To = PackPrice{tier.UnitsPerPack, after.price()}
		if item, ok := batch.pricesByTierID[tier.ID]; ok {
			if storedPrice(item).Equal(after.price()) {
				continue
			}
			change.From = &PackPrice{before, storedPrice(item)}
		}
		plan.Prices = append(plan.Prices, change)
	}
	return plan, nil
}

// closedPricesElsewhere is the closed prices that resizing tiers would drop
// from the lists other than priceListID, by tier.
func (w Writer) closedPricesElsewhere(ctx context.Context, priceListID int64, tierIDs []int64) (map[int64][]models.PriceListItem, error) {
	items, err := getWhereIn(ctx, scoped[models.PriceListItem](w.workspaceID).
		Where("price_list_id", "!=", priceListID).WhereNotNull("pack_price_cents").OrderBy("id"),
		"packaging_tier_id", slices.Compact(slices.Sorted(slices.Values(tierIDs))))
	if err != nil {
		return nil, err
	}
	byTier := make(map[int64][]models.PriceListItem)
	for _, item := range items {
		byTier[item.PackagingTierID] = append(byTier[item.PackagingTierID], item)
	}
	return byTier, nil
}

// HideProducts takes products of the workspace out of every buyer's catalog.
func (w Writer) HideProducts(ctx context.Context, ids []int64) error {
	for part := range slices.Chunk(ids, maxBound) {
		if _, err := scoped[models.Product](w.workspaceID).WhereIn("id", part).
			Update(ctx, db.Values{"active": false}); err != nil {
			return err
		}
	}
	return nil
}
