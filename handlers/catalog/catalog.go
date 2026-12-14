package catalog

import (
	"fmt"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/intent"
	"app/models"
	"app/offers"
	"app/sharelinks"
)

type unlockForm struct {
	Pin string `json:"pin"`
}

func (f *unlockForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Pin, rule.Required, rule.Max(72)))
}

// Show renders the buyer catalog for /c/{token}. Revoked, inactive, and
// expired links answer 404. PIN-protected links render only the unlock
// prompt until the visitor submits the PIN; products and prices never
// reach the page before that.
func Show(r *web.Request) *web.Response {
	resolved, ok, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	link, workspace, priceList := resolved.Link, resolved.Workspace, resolved.PriceList
	buyer := intent.BuyerFromRequest(r, link)
	locked := link.PinHash != nil && !buyer.Unlocked
	props := inertia.Props{
		"workspace":   workspace,
		"link":        buyerLinkView(link),
		"price_list":  priceList,
		"locked":      locked,
		"currency":    string(priceList.Currency),
		"show_prices": priceList.ShowPrices,
	}
	var image string
	if !locked {
		products, err := offers.New(link, priceList).Products(r)
		if err != nil {
			return web.Fail(err)
		}
		props["products"] = products
		categories, err := buyerCategories(r, link, products)
		if err != nil {
			return web.Fail(err)
		}
		props["categories"] = categories
		if len(products) > 0 && products[0].ThumbURL != nil {
			image = *products[0].ThumbURL
		}
	}
	mergeHead(r, link, workspace, image, !locked)
	resp := inertia.Render("Catalog/Show", props)
	resp = buyer.EnsureUnlockCookie(resp, link)
	return intent.EnsureSessionCookie(r, resp)
}

func Unlock(r *web.Request) *web.Response {
	resolved, ok, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	link := resolved.Link
	if link.PinHash == nil {
		return web.RedirectRoute("catalog.show", "token", link.Token)
	}
	form, err := r.Validate[unlockForm]()
	if err != nil {
		return web.Fail(err)
	}
	if !hash.Check(form.Pin, *link.PinHash) {
		return web.Fail(invalid("pin", "PIN incorrecto."))
	}
	return intent.GrantUnlock(r, link, web.RedirectRoute("catalog.show", "token", link.Token))
}

// buyerLink is the only link shape buyers receive: the internal
// client_label and PIN hash never leave the admin hub.
type buyerLink struct {
	Token string           `json:"token"`
	Title string           `json:"title"`
	Scope models.LinkScope `json:"scope"`
}

func buyerLinkView(link models.CatalogLink) buyerLink {
	return buyerLink{Token: link.Token, Title: link.Title, Scope: link.Scope}
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

// resolve loads the route token's link through the sharelinks module and
// reports whether buyers may open it right now.
func resolve(r *web.Request) (sharelinks.Resolved, bool, error) {
	return sharelinks.ResolveAvailable(r, r.PathValue("token"))
}

func mergeHead(r *web.Request, link models.CatalogLink, workspace models.Workspace, productImage string, open bool) {
	description := fmt.Sprintf("%s · Catálogo mayorista privado", workspace.Name)
	if open {
		description = fmt.Sprintf("%s · Precios por embalaje para mayoristas", workspace.Name)
	}
	merged := head.Head{
		Title:       link.Title,
		Description: description,
		Type:        "website",
		SiteName:    workspace.Name,
		Robots:      "noindex, nofollow",
	}
	image := productImage
	if workspace.LogoPath != nil && *workspace.LogoPath != "" {
		image = *workspace.LogoPath
	}
	if image == "" {
		image = "/og-default.png"
	}
	merged.Images = []head.Image{{URL: image, Alt: workspace.Name}}
	head.Merge(r, merged)
}

type buyerCategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// buyerCategories lists only the categories that have a product on this
// link, so buyers never see empty filters.
func buyerCategories(r *web.Request, link models.CatalogLink, products []offers.Product) ([]buyerCategory, error) {
	seen := map[int64]bool{}
	ids := []int64{}
	for _, product := range products {
		if product.CategoryID != nil && !seen[*product.CategoryID] {
			seen[*product.CategoryID] = true
			ids = append(ids, *product.CategoryID)
		}
	}
	if len(ids) == 0 {
		return []buyerCategory{}, nil
	}
	rows, err := db.Table("categories").Select("id", "name").
		WhereEq("workspace_id", link.WorkspaceID).
		WhereIn("id", ids).OrderBy("sort_order").OrderBy("name").OrderBy("id").
		Get[models.Category](r)
	if err != nil {
		return nil, err
	}
	out := make([]buyerCategory, 0, len(rows))
	for _, row := range rows {
		out = append(out, buyerCategory{ID: row.ID, Name: row.Name})
	}
	return out, nil
}
