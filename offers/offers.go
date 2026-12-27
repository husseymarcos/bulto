// Package offers is the one place that decides what a share link
// (/c/{token}) offers its buyers, and at what price.
//
// The rules it owns:
//
//   - Offered products are active products of the link's workspace. A
//     curated link offers only its picked products, in pick order.
//   - A tier with no price in the link's price list (a shown list with no
//     item for the tier) is not shown on the buyer page and is rejected
//     at quote time with ErrNoPrice: the tiers buyers see are exactly the
//     tiers they can quote. A list that hides prices shows every tier as
//     hidden and quotes it at hidden prices, with no price item needed.
//   - Out-of-stock products are shown on the buyer page but cannot be
//     quoted (ErrOutOfStock).
package offers

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	pricing "app/internal/catalog"
	"app/internal/sqlutil"
	"app/models"
)

// Offer is what one share link offers: its workspace catalog scope priced
// from one price list. Build it from a link buyers may open (see
// sharelinks.ResolveAvailable) and that link's price list.
type Offer struct {
	link      models.CatalogLink
	priceList models.PriceList
}

func New(link models.CatalogLink, priceList models.PriceList) Offer {
	return Offer{link: link, priceList: priceList}
}

// ForPriceList is what a full-catalog link on this price list would
// offer, without needing a link: a member checking prices sees exactly
// the products, tiers and prices a buyer would.
func ForPriceList(priceList models.PriceList) Offer {
	return Offer{
		link:      models.CatalogLink{WorkspaceID: priceList.WorkspaceID, Scope: models.ScopeFull},
		priceList: priceList,
	}
}

// Tier is one packaging tier as buyers see it. UnitPriceCents is the
// per-unit price in minor units, as a string; it is nil when the price
// list hides prices. PackPriceCents is the closed price of a whole pack,
// absent when a pack simply costs its units.
type Tier struct {
	ID             int64   `json:"id"`
	Label          string  `json:"label"`
	UnitsPerPack   int64   `json:"units_per_pack"`
	MinPacks       int64   `json:"min_packs"`
	UnitPriceCents *string `json:"unit_price_cents"`
	PackPriceCents *string `json:"pack_price_cents,omitzero"`
	Hidden         bool    `json:"hidden"`
}

// Product is one offered product on the buyer page. The buyer product
// scans ([Offer.Products] and its helpers) never load Description, so
// it is nil there and omitted from the JSON; buyers fetch it on demand
// through [Offer.Description] and [Offer.Descriptions], so a catalog's
// descriptions do not delay the first paint. The field stays for rows
// built from builder-scanned [ProductRow]s (the member price book),
// whose scan still selects the column.
type Product struct {
	ID          int64   `json:"id"`
	CategoryID  *int64  `json:"category_id"`
	SKU         string  `json:"sku"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	StockStatus string  `json:"stock_status"`
	ThumbURL    *string `json:"thumb_url"`
	Tiers       []Tier  `json:"tiers"`

	// CategoryName and CategorySortOrder carry the product's category
	// (workspace-scoped join hit) for callers that list categories beside
	// the products. They are never serialized: the cached buyer payload
	// stays byte-identical, and ProductsForIDs leaves both unset.
	// CategoryName is nil when the product has no (visible) category.
	CategoryName      *string `json:"-"`
	CategorySortOrder int64   `json:"-"`
}

// Products returns the buyer view of this link: offered products in link
// order, each with its shown tiers priced from the link's price list.
//
// It loads the page in narrow scans grouped in Go: the offered products
// with each one's first image, and the tiers with their prices in one
// joined scan (a single snapshot, so a pack-size and price change
// committed together can never appear half-changed). Joining tiers
// into the product scan repeats every product field on each tier row,
// and binding every product id into list queries seeks per product; at
// catalog scale both cost multiples of index scans whose rows map
// straight into the page. Curated links pick at most twenty products,
// so they keep the list-bound tier query instead of scanning the
// workspace.
func (o Offer) Products(ctx context.Context) ([]Product, error) {
	rows, err := o.productRows(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []Product{}, nil
	}
	if _, err := pricing.ParseCurrency(string(o.priceList.Currency)); err != nil {
		return nil, err
	}
	tiers, prices, err := o.tierRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	return o.buildProducts(ctx, rows, tiers, prices)
}

// ProductsForIDs is [Offer.Products] for the given products of a full-scope
// offer, in the given order: the same rows, shown tiers, and prices, loaded
// for just those products. The price book pages through a catalog with it,
// so a page pays for one page of products instead of the whole catalog.
// Ids that are not offered (inactive, another workspace's) are skipped.
func (o Offer) ProductsForIDs(ctx context.Context, ids []int64) ([]Product, error) {
	if len(ids) == 0 {
		return []Product{}, nil
	}
	rows, err := o.productRowsForIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	built, err := o.ProductsFromRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]Product, len(built))
	for _, product := range built {
		byID[product.ID] = product
	}
	ordered := make([]Product, 0, len(ids))
	for _, id := range ids {
		if product, offered := byID[id]; offered {
			ordered = append(ordered, product)
		}
	}
	return ordered, nil
}

// ProductsFromRows is [Offer.Products] for already-loaded [ProductRow]s,
// in row order: their shown tiers and prices in one list-bound scan. The
// price book paginates ProductRows itself, so a page loads its product
// rows once instead of paging ids and then refetching them.
func (o Offer) ProductsFromRows(ctx context.Context, rows []ProductRow) ([]Product, error) {
	if len(rows) == 0 {
		return []Product{}, nil
	}
	if _, err := pricing.ParseCurrency(string(o.priceList.Currency)); err != nil {
		return nil, err
	}
	tiers, prices, err := o.pickedTierRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	return o.buildProducts(ctx, rows, tiers, prices)
}

// buildProducts assembles priced products from their rows and the tiers
// with their prices, dropping tiers a shown list does not price.
func (o Offer) buildProducts(ctx context.Context, rows []ProductRow, tiers []tierRow, prices map[int64]pricing.TierPrice) ([]Product, error) {
	disk := storage.Use("public")
	out := make([]Product, 0, len(rows))
	index := make(map[int64]int, len(rows))
	for _, row := range rows {
		product := Product{
			ID: row.ProductID, CategoryID: row.CategoryID, SKU: row.SKU, Name: row.Name,
			Description: row.Description, StockStatus: row.StockStatus, Tiers: []Tier{},
			CategoryName: row.CategoryName, CategorySortOrder: row.CategorySortOrder,
		}
		if row.ImagePath != nil {
			url, err := disk.URL(ctx, *row.ImagePath)
			if err != nil {
				return nil, err
			}
			product.ThumbURL = &url
		}
		index[row.ProductID] = len(out)
		out = append(out, product)
	}
	for _, tier := range tiers {
		pos, offered := index[tier.ProductID]
		if !offered {
			continue
		}
		row := Tier{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack,
			MinPacks: tier.MinPacks, Hidden: !o.priceList.ShowPrices,
		}
		if o.priceList.ShowPrices {
			price, priced := prices[tier.ID]
			if !priced || price.UnitCents < 0 {
				continue
			}
			unitText := strconv.FormatInt(price.UnitCents, 10)
			row.UnitPriceCents = &unitText
			if price.PackCents != nil {
				packText := strconv.FormatInt(*price.PackCents, 10)
				row.PackPriceCents = &packText
			}
		}
		out[pos].Tiers = append(out[pos].Tiers, row)
	}
	return out, nil
}

// Description is one offered product's description, loaded on its own so
// the buyer page can defer every description out of its first payload.
type Description struct {
	ID          int64   `json:"id"`
	Description *string `json:"description"`
}

// Description returns one offered product's description (nil when the
// product has none). offered is false when this link does not offer the
// product — unknown, inactive, another workspace, or not picked by a
// curated link — so callers can answer 404 without leaking whether the
// product exists.
func (o Offer) Description(ctx context.Context, productID int64) (desc *string, offered bool, err error) {
	rows, err := o.descriptionRows(ctx, &productID)
	if err != nil {
		return nil, false, err
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	return rows[0].Description, true, nil
}

// Descriptions returns every offered product's description in link order,
// the order [Offer.Products] uses.
func (o Offer) Descriptions(ctx context.Context) ([]Description, error) {
	return o.descriptionRows(ctx, nil)
}

// descriptionRows loads offered products' ids and descriptions in link
// order, optionally narrowed to one product.
func (o Offer) descriptionRows(ctx context.Context, onlyID *int64) ([]Description, error) {
	query := `select products.id, products.description from products`
	args := []any{}
	order := " order by products.sort_order asc, products.id asc"
	if o.link.Scope != models.ScopeFull {
		query += `
		join catalog_link_products as picks
			on picks.product_id = products.id
			and picks.workspace_id = products.workspace_id
			and picks.catalog_link_id = ?`
		args = append(args, o.link.ID)
		order = " order by picks.sort_order asc, picks.id asc"
	}
	query += ` where products.workspace_id = ? and products.active = ?`
	args = append(args, o.link.WorkspaceID, true)
	if onlyID != nil {
		query += ` and products.id = ?`
		args = append(args, *onlyID)
	}
	query += order

	rows, err := pageQuery(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Description{}
	var id int64
	var description sql.NullString
	for rows.Next() {
		if err := rows.Scan(&id, &description); err != nil {
			return nil, err
		}
		row := Description{ID: id}
		if description.Valid {
			v := description.String
			row.Description = &v
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// The page scans below run as written SQL with manual row scanning
// instead of the query builder's reflection scan: at catalog scale the
// reflection (a fresh destination slice and boxed field pointers per
// row) costs a double-digit share of the page load, measured against
// the builder form. QueryContext does not rewrite ? placeholders, so
// pageQuery rebinds them for PostgreSQL itself.

// pageQuery runs one buyer-page scan on the request's connection.
func pageQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	conn := db.From(ctx)
	return conn.QueryContext(ctx, sqlutil.RebindPlaceholders(conn.Dialect(), query), args...)
}

// ProductRow is one offered product with its first image's resolved
// path (the generated thumbnail when it has one, else the original;
// nil when the product has no image). It is exported so a caller can
// paginate these rows itself (the price book) and hand the page to
// [Offer.ProductsFromRows]; the db tags map the builder's columns onto
// it (id, image_path) when it is scanned as a query result instead of
// by the manual scans below. The manual buyer scans never select
// description, so Description is nil on their rows; only a builder
// scan that selects the column (the price book) fills it.
type ProductRow struct {
	ProductID   int64 `db:"id"`
	CategoryID  *int64
	SKU         string
	Name        string
	Description *string
	StockStatus string
	ImagePath   *string
	// CategoryName/CategorySortOrder are set only by productRows (the
	// whole-catalog scan); productRowsForIDs and builder scans leave
	// both zero.
	CategoryName      *string `db:"-"`
	CategorySortOrder int64   `db:"-"`
}

// productRows loads the offered products with their first images, in
// link order: by sort order for a full link, by pick order for a
// curated one.
func (o Offer) productRows(ctx context.Context) ([]ProductRow, error) {
	query := `
		select products.id, products.category_id, products.sku, products.name,
			products.stock_status,
			case when first_image.thumb_path is not null and first_image.thumb_path <> ''
				then first_image.thumb_path else first_image.storage_path end,
			categories.name, categories.sort_order
		from products`
	args := []any{}
	order := " order by products.sort_order asc, products.id asc"
	if o.link.Scope != models.ScopeFull {
		query += `
		join catalog_link_products as picks
			on picks.product_id = products.id
			and picks.workspace_id = products.workspace_id
			and picks.catalog_link_id = ?`
		args = append(args, o.link.ID)
		order = " order by picks.sort_order asc, picks.id asc"
	}
	query += `
		left join categories on categories.id = products.category_id
			and categories.workspace_id = products.workspace_id
		left join product_images as first_image on first_image.id = (
			select id from product_images
			where workspace_id = products.workspace_id and product_id = products.id
			order by sort_order asc, id asc limit 1)
		where products.workspace_id = ? and products.active = ?` + order
	args = append(args, o.link.WorkspaceID, true)

	rows, err := pageQuery(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProductRows(rows, true)
}

// productRowsForIDs loads the given offered products with their first
// images, as productRows does for a whole full-scope catalog.
func (o Offer) productRowsForIDs(ctx context.Context, ids []int64) ([]ProductRow, error) {
	placeholders := make([]string, len(ids))
	args := []any{o.link.WorkspaceID, true}
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := `
		select products.id, products.category_id, products.sku, products.name,
			products.stock_status,
			case when first_image.thumb_path is not null and first_image.thumb_path <> ''
				then first_image.thumb_path else first_image.storage_path end
		from products
		left join product_images as first_image on first_image.id = (
			select id from product_images
			where workspace_id = products.workspace_id and product_id = products.id
			order by sort_order asc, id asc limit 1)
		where products.workspace_id = ? and products.active = ?
			and products.id in (` + strings.Join(placeholders, ", ") + `)
		order by products.sort_order asc, products.id asc`
	rows, err := pageQuery(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProductRows(rows, false)
}

// scanProductRows scans productRows output; withCategory adds the trailing
// categories.name/sort_order columns the whole-catalog scan selects.
func scanProductRows(rows *sql.Rows, withCategory bool) ([]ProductRow, error) {
	out := []ProductRow{}
	var id int64
	var categoryID sql.NullInt64
	var sku, name, stock string
	var imagePath, categoryName sql.NullString
	var categorySort sql.NullInt64
	for rows.Next() {
		var err error
		if withCategory {
			err = rows.Scan(&id, &categoryID, &sku, &name, &stock, &imagePath, &categoryName, &categorySort)
		} else {
			err = rows.Scan(&id, &categoryID, &sku, &name, &stock, &imagePath)
		}
		if err != nil {
			return nil, err
		}
		row := ProductRow{ProductID: id, SKU: sku, Name: name, StockStatus: stock}
		if categoryID.Valid {
			v := categoryID.Int64
			row.CategoryID = &v
		}
		if imagePath.Valid {
			v := imagePath.String
			row.ImagePath = &v
		}
		if withCategory && categoryName.Valid {
			v := categoryName.String
			row.CategoryName = &v
			row.CategorySortOrder = categorySort.Int64
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// tierRow is one packaging tier of the workspace.
type tierRow struct {
	ID           int64
	ProductID    int64
	Label        string
	UnitsPerPack int64
	MinPacks     int64
}

// tierRows loads the offered products' tiers in tier order and, for a
// shown list, their prices keyed by tier id (nil for a hidden list),
// always in ONE joined statement so tiers and prices come from a
// single snapshot. A full link scans the workspace's tiers — every
// active product is offered, so the scan needs no product list — and
// Products drops tiers of products it does not offer. A curated link
// binds its few product ids instead.
func (o Offer) tierRows(ctx context.Context, products []ProductRow) ([]tierRow, map[int64]pricing.TierPrice, error) {
	if o.link.Scope != models.ScopeFull {
		return o.pickedTierRows(ctx, products)
	}
	if !o.priceList.ShowPrices {
		return o.scanPricedTiers(ctx, `
			select packaging_tiers.id, packaging_tiers.product_id, packaging_tiers.label,
				packaging_tiers.units_per_pack, packaging_tiers.min_packs,
				null as unit_price_cents, null as pack_price_cents
			from packaging_tiers
			where packaging_tiers.workspace_id = ?
			order by packaging_tiers.product_id asc, packaging_tiers.sort_order asc, packaging_tiers.id asc`, o.link.WorkspaceID)
	}
	return o.scanPricedTiers(ctx, `
		select packaging_tiers.id, packaging_tiers.product_id, packaging_tiers.label,
			packaging_tiers.units_per_pack, packaging_tiers.min_packs,
			price_list_items.unit_price_cents, price_list_items.pack_price_cents
		from packaging_tiers
		left join price_list_items
			on price_list_items.packaging_tier_id = packaging_tiers.id
			and price_list_items.workspace_id = ?
			and price_list_items.price_list_id = ?
		where packaging_tiers.workspace_id = ?
		order by packaging_tiers.product_id asc, packaging_tiers.sort_order asc, packaging_tiers.id asc`,
		o.priceList.WorkspaceID, o.priceList.ID, o.link.WorkspaceID)
}

// scanPricedTiers loads tiers in the order the given query returns
// them, with each tier's price from the same statement (a NULL price
// for hidden lists, whose queries skip the price join entirely).
func (o Offer) scanPricedTiers(ctx context.Context, query string, args ...any) ([]tierRow, map[int64]pricing.TierPrice, error) {
	rows, err := pageQuery(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	tiers := []tierRow{}
	var prices map[int64]pricing.TierPrice
	if o.priceList.ShowPrices {
		prices = map[int64]pricing.TierPrice{}
	}
	var id, productID, units, min int64
	var label string
	var cents, packCents sql.NullInt64
	for rows.Next() {
		if err := rows.Scan(&id, &productID, &label, &units, &min, &cents, &packCents); err != nil {
			return nil, nil, err
		}
		tiers = append(tiers, tierRow{ID: id, ProductID: productID, Label: label, UnitsPerPack: units, MinPacks: min})
		if prices != nil && cents.Valid {
			price := pricing.PerUnit(cents.Int64)
			if packCents.Valid {
				pack := packCents.Int64
				price.PackCents = &pack
			}
			prices[id] = price
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return tiers, prices, nil
}

// pickedTierRows is tierRows for a curated link: the picked products'
// tiers in one list-bound joined query (no price join for a hidden
// list).
func (o Offer) pickedTierRows(ctx context.Context, products []ProductRow) ([]tierRow, map[int64]pricing.TierPrice, error) {
	placeholders := make([]string, len(products))
	args := []any{}
	priceColumns := "null as unit_price_cents, null as pack_price_cents"
	join := ""
	if o.priceList.ShowPrices {
		args = append(args, o.priceList.WorkspaceID, o.priceList.ID)
		priceColumns = "price_list_items.unit_price_cents, price_list_items.pack_price_cents"
		join = `
		left join price_list_items
			on price_list_items.packaging_tier_id = packaging_tiers.id
			and price_list_items.workspace_id = ?
			and price_list_items.price_list_id = ?`
	}
	args = append(args, o.link.WorkspaceID)
	for i, product := range products {
		placeholders[i] = "?"
		args = append(args, product.ProductID)
	}
	query := `
		select packaging_tiers.id, packaging_tiers.product_id, packaging_tiers.label,
			packaging_tiers.units_per_pack, packaging_tiers.min_packs,
			` + priceColumns + `
		from packaging_tiers` + join + `
		where packaging_tiers.workspace_id = ?
			and packaging_tiers.product_id in (` + strings.Join(placeholders, ", ") + `)
		order by packaging_tiers.sort_order asc, packaging_tiers.id asc`
	return o.scanPricedTiers(ctx, query, args...)
}

// Offers reports whether buyers of this link can see the product: an
// active product of the workspace, picked for curated links.
func (o Offer) Offers(ctx context.Context, productID int64) (bool, error) {
	if o.link.Scope != models.ScopeFull {
		return db.Table("catalog_link_products").
			Join("products", "products.id", "=", "catalog_link_products.product_id").
			WhereEq("catalog_link_products.workspace_id", o.link.WorkspaceID).
			WhereEq("catalog_link_products.catalog_link_id", o.link.ID).
			WhereEq("catalog_link_products.product_id", productID).
			WhereEq("products.workspace_id", o.link.WorkspaceID).
			WhereEq("products.active", true).
			Exists(ctx)
	}
	return model.Query[models.Product]().
		WhereEq("workspace_id", o.link.WorkspaceID).
		WhereEq("id", productID).
		WhereEq("active", true).
		Exists(ctx)
}

func pricingTier(tier models.PackagingTier) pricing.Tier {
	return pricing.Tier{
		ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, MinPacks: tier.MinPacks,
	}
}
