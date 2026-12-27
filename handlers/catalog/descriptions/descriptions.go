// Package descriptions serves the buyer catalog's deferred product
// descriptions: one on sheet open, all of them on the first search.
package descriptions

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/buyervisit"
)

// Product descriptions stay out of the catalog page's first payload.
// Buyers fetch one when a product sheet opens and all of them when a
// search first needs text beyond names, SKUs, and categories. Both
// endpoints answer only for products this link offers, and only to
// unlocked buyers: a locked visit learns nothing here either.

type productDescription struct {
	Description *string `json:"description"`
}

// Show answers one offered product's description, or 404 when this
// link does not offer the product.
func Show(r *web.Request) *web.Response {
	// Link-only resolve: RequireUnlocked + Offer.Description need only
	// link Scope/ID/WorkspaceID. Composite FKs (foreign_keys on) guarantee
	// workspace/price-list rows exist; member absence never 404s. Offer
	// ignores priceList here but reads it elsewhere — revisit if needed.
	visit, err := buyervisit.ResolveLink(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	if err := visit.RequireUnlocked(); err != nil {
		return buyervisit.Fail(err)
	}
	productID, err := strconv.ParseInt(r.PathValue("product"), 10, 64)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	description, offered, err := visit.Offer.Description(r, productID)
	if err != nil {
		return buyervisit.Fail(err)
	}
	if !offered {
		return web.Abort(http.StatusNotFound)
	}
	return web.JSON(productDescription{Description: description}).
		WithHeader("Cache-Control", "private, no-store")
}

// Index answers every offered product's description as
// [id, description] pairs in link order, skipping products with none.
// Pairs keep each description attached to its product even if the
// catalog changed since the buyer page loaded.
func Index(r *web.Request) *web.Response {
	// Link-only resolve: RequireUnlocked + Offer.Descriptions need only
	// link Scope/ID/WorkspaceID. Composite FKs (foreign_keys on) guarantee
	// workspace/price-list rows exist; member absence never 404s. Offer
	// ignores priceList here but reads it elsewhere — revisit if needed.
	visit, err := buyervisit.ResolveLink(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	if err := visit.RequireUnlocked(); err != nil {
		return buyervisit.Fail(err)
	}
	rows, err := visit.Offer.Descriptions(r)
	if err != nil {
		return buyervisit.Fail(err)
	}
	pairs := make([][2]any, 0, len(rows))
	for _, row := range rows {
		if row.Description == nil || *row.Description == "" {
			continue
		}
		pairs = append(pairs, [2]any{row.ID, *row.Description})
	}
	return web.JSON(pairs).WithHeader("Cache-Control", "private, no-store")
}
