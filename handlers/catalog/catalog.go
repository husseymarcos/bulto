package catalog

import (
	"errors"
	"fmt"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/buyervisit"
	"app/companylogo"
	"app/httperr"
	"app/internal/chunk"
	"app/models"
	"app/services"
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
	visit, err := buyervisit.Resolve(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	page, err := services.From(r).CatalogPages.Page(r, visit)
	if err != nil {
		return buyervisit.Fail(err)
	}
	logo, err := companylogo.For(r, visit.Workspace)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{
		"workspace":   visit.Workspace,
		"logo":        logo,
		"link":        buyerLinkView(visit.Link),
		"price_list":  visit.PriceList,
		"locked":      page.Locked,
		"currency":    string(visit.PriceList.Currency),
		"show_prices": visit.PriceList.ShowPrices,
	}
	if !page.Locked {
		props["categories"] = page.CategoriesJSON
		phoneRequired, err := visit.PhoneRequired(r)
		if err != nil {
			return web.Fail(err)
		}
		props["phone_required"] = phoneRequired
	}
	mergeHead(r, visit.Link, visit.Workspace, logo, page.CoverImage, !page.Locked)
	if page.Locked {
		return visit.EnsureCookies(r, inertia.Render("Catalog/Show", props))
	}
	return visit.EnsureCookies(r, chunk.Render(r, "Catalog/Show", props, "products", page.Products()))
}

func Unlock(r *web.Request) *web.Response {
	visit, err := buyervisit.Resolve(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	if !visit.HasPIN() {
		return web.RedirectRoute("catalog.show", "token", visit.Link.Token)
	}
	form, err := r.Validate[unlockForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := visit.CheckPIN(form.Pin); err != nil {
		if errors.Is(err, buyervisit.ErrWrongPIN) {
			return web.Fail(httperr.Invalid("pin", "PIN incorrecto."))
		}
		return web.Fail(err)
	}
	return visit.GrantUnlock(r, web.RedirectRoute("catalog.show", "token", visit.Link.Token))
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

func mergeHead(r *web.Request, link models.CatalogLink, workspace models.Workspace, logo *companylogo.View, productImage string, open bool) {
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
	image := head.Image{URL: productImage, Alt: workspace.Name}
	if logo != nil {
		image.URL, image.Width, image.Height = logo.URL, int(logo.Width), int(logo.Height)
	}
	if image.URL == "" {
		image.URL = "/og-default.png"
	}
	merged.Images = []head.Image{image}
	head.Merge(r, merged)
}
