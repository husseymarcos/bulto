// Package descriptions serves the buyer catalog's deferred product
// descriptions: one on sheet open, all of them on the first search.
package descriptions

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/buyervisit"
	"app/intent"
	"app/internal/sqlutil"
	"app/models"
)

// Product descriptions stay out of the catalog page's first payload.
// Buyers fetch one when a product sheet opens and all of them when a
// search first needs text beyond names, SKUs, and categories. Both
// endpoints answer only for products this link offers, and only to
// unlocked buyers: a locked visit learns nothing here either.
//
// Each fetch folds link resolution and the description load into one
// statement: token, active, and expiry (null or strictly after now,
// the AvailableAt rule) run in WHERE, while the product and pick
// predicates stay in JOIN ON clauses behind an offered bit — putting
// them in WHERE would answer a locked buyer 404 for an unpicked
// product instead of 403. Go then decodes in the sequential order:
// no row is an unavailable link, a locked buyer is 403, a bad product
// id is 404, and only then does not-offered answer 404.

type productDescription struct {
	Description *string `json:"description"`
}

type descriptionRow struct {
	ID          int64
	Description *string
}

// requireUnlocked applies the resolve-then-unlock check to the link
// subset the folded statement scanned, with the same semantics
// ResolveLink used: BuyerFromRequest reads ID and PIN hash from it.
func requireUnlocked(r *web.Request, link models.CatalogLink) error {
	visit := buyervisit.New(link, models.Workspace{}, models.PriceList{},
		intent.BuyerFromRequest(r, link))
	return visit.RequireUnlocked()
}

func linkSubset(id int64, pinHash sql.NullString, scope string) models.CatalogLink {
	link := models.CatalogLink{ID: id, Scope: models.LinkScope(scope)}
	if pinHash.Valid {
		v := pinHash.String
		link.PinHash = &v
	}
	return link
}

// descriptionsQuery runs one descriptions scan, rebinding placeholders
// for PostgreSQL as offers.pageQuery does.
func descriptionsQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	conn := db.From(ctx)
	return conn.QueryContext(ctx, sqlutil.RebindPlaceholders(conn.Dialect(), query), args...)
}

// Show answers one offered product's description, or 404 when this
// link does not offer the product.
func Show(r *web.Request) *web.Response {
	productID, parseErr := strconv.ParseInt(r.PathValue("product"), 10, 64)
	bindID := productID
	if parseErr != nil {
		bindID = -1 // impossible id: no product matches, answered after the lock check
	}
	rows, err := descriptionsQuery(r, `
		select l.id, l.pin_hash, l.scope,
			(case when l.scope = 'full'
				then (case when p.id is not null then 1 else 0 end)
				else (case when picks.id is not null then 1 else 0 end)
			 end) as offered_bit,
			p.description
		from catalog_links l
		left join products p
			on p.id = ? and p.workspace_id = l.workspace_id and p.active = ?
		left join catalog_link_products picks
			on l.scope <> 'full'
			and picks.product_id = p.id
			and picks.workspace_id = p.workspace_id
			and picks.catalog_link_id = l.id
		where l.token = ? and l.active = ? and (l.expires_at is null or l.expires_at > ?)`,
		bindID, true, r.PathValue("token"), true, time.Now())
	if err != nil {
		return buyervisit.Fail(err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return buyervisit.Fail(err)
		}
		return web.Abort(http.StatusNotFound)
	}
	var linkID, offered int64
	var pinHash, scope, description sql.NullString
	if err := rows.Scan(&linkID, &pinHash, &scope, &offered, &description); err != nil {
		return buyervisit.Fail(err)
	}
	if err := requireUnlocked(r, linkSubset(linkID, pinHash, scope.String)); err != nil {
		return buyervisit.Fail(err)
	}
	if parseErr != nil || offered == 0 {
		return web.Abort(http.StatusNotFound)
	}
	var desc *string
	if description.Valid {
		v := description.String
		desc = &v
	}
	return web.JSON(productDescription{Description: desc}).
		WithHeader("Cache-Control", "private, no-store")
}

// Index answers every offered product's description as
// [id, description] pairs in link order, skipping products with none.
// Pairs keep each description attached to its product even if the
// catalog changed since the buyer page loaded.
func Index(r *web.Request) *web.Response {
	rows, err := descriptionsQuery(r, `
		select l.id, l.pin_hash, l.scope, p.id, p.description,
			(case when l.scope = 'full'
				then (case when p.id is not null then 1 else 0 end)
				else (case when picks.id is not null then 1 else 0 end)
			 end) as offered_bit
		from catalog_links l
		left join products p
			on p.workspace_id = l.workspace_id and p.active = ?
			and (l.scope = 'full' or exists (select 1 from catalog_link_products cp where cp.catalog_link_id = l.id and cp.product_id = p.id and cp.workspace_id = p.workspace_id))
		left join catalog_link_products picks
			on l.scope <> 'full'
			and picks.product_id = p.id
			and picks.workspace_id = p.workspace_id
			and picks.catalog_link_id = l.id
		where l.token = ? and l.active = ? and (l.expires_at is null or l.expires_at > ?)
		order by (case when l.scope = 'full' then p.sort_order else picks.sort_order end) asc,
			(case when l.scope = 'full' then p.id else picks.id end) asc`,
		true, r.PathValue("token"), true, time.Now())
	if err != nil {
		return buyervisit.Fail(err)
	}
	defer rows.Close()
	found := false
	out := []descriptionRow{}
	var linkID, offered int64
	var pinHash, scope, description sql.NullString
	var productID sql.NullInt64
	for rows.Next() {
		if err := rows.Scan(&linkID, &pinHash, &scope, &productID, &description, &offered); err != nil {
			return buyervisit.Fail(err)
		}
		if !found {
			found = true
			if err := requireUnlocked(r, linkSubset(linkID, pinHash, scope.String)); err != nil {
				return buyervisit.Fail(err)
			}
		}
		if offered == 0 {
			continue
		}
		row := descriptionRow{ID: productID.Int64}
		if description.Valid {
			v := description.String
			row.Description = &v
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return buyervisit.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	pairs := make([][2]any, 0, len(out))
	for _, row := range out {
		if row.Description == nil || *row.Description == "" {
			continue
		}
		pairs = append(pairs, [2]any{row.ID, *row.Description})
	}
	return web.JSON(pairs).WithHeader("Cache-Control", "private, no-store")
}
