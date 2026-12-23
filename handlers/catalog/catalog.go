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
	phoneRequired := false
	if !page.Locked {
		phoneRequired, err = visit.PhoneRequired(r)
		if err != nil {
			return web.Fail(err)
		}
	}
	props := buyerProps(visit, page, logo, phoneRequired)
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

type buyerWorkspace struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type buyerLink struct {
	Token string           `json:"token"`
	Title string           `json:"title"`
	Scope models.LinkScope `json:"scope"`
}

// buyerProps is everything a buyer's page receives, and buyers can read all of
// it in the page source. It names each field instead of passing models, so a
// new model field stays private. Show adds the products, already compressed,
// once the page is unlocked.
func buyerProps(visit buyervisit.Visit, page buyervisit.CachedPage, logo *companylogo.View, phoneRequired bool) inertia.Props {
	props := inertia.Props{
		"workspace":   buyerWorkspace{Name: visit.Workspace.Name, Slug: visit.Workspace.Slug},
		"logo":        logo,
		"link":        buyerLink{Token: visit.Link.Token, Title: visit.Link.Title, Scope: visit.Link.Scope},
		"locked":      page.Locked,
		"currency":    string(visit.PriceList.Currency),
		"show_prices": visit.PriceList.ShowPrices,
	}
	if !page.Locked {
		props["categories"] = page.CategoriesJSON
		props["phone_required"] = phoneRequired
	}
	return props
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
