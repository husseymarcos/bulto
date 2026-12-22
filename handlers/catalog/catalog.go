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
	"app/httperr"
	"app/models"
	"app/services"
	"app/workspacelogo"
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
	logoURL, err := workspacelogo.URL(r, visit.Workspace.LogoPath)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{
		"workspace":   buyerWorkspaceView(visit.Workspace, logoURL),
		"link":        buyerLinkView(visit.Link),
		"price_list":  visit.PriceList,
		"locked":      page.Locked,
		"currency":    string(visit.PriceList.Currency),
		"show_prices": visit.PriceList.ShowPrices,
	}
	if !page.Locked {
		props["products"] = page.ProductsJSON
		props["categories"] = page.CategoriesJSON
		phoneRequired, err := visit.PhoneRequired(r)
		if err != nil {
			return web.Fail(err)
		}
		props["phone_required"] = phoneRequired
	}
	mergeHead(r, visit.Link, visit.Workspace, logoURL, page.CoverImage, !page.Locked)
	resp := inertia.Render("Catalog/Show", props)
	return visit.EnsureCookies(r, resp)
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

// buyerWorkspace is the only workspace shape buyers receive.
type buyerWorkspace struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Slug    string  `json:"slug"`
	LogoURL *string `json:"logo_url"`
}

func buyerWorkspaceView(workspace models.Workspace, logoURL *string) buyerWorkspace {
	return buyerWorkspace{
		ID:      workspace.ID,
		Name:    workspace.Name,
		Slug:    workspace.Slug,
		LogoURL: logoURL,
	}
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

func mergeHead(r *web.Request, link models.CatalogLink, workspace models.Workspace, logoURL *string, productImage string, open bool) {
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
	if logoURL != nil && *logoURL != "" {
		image = *logoURL
	}
	if image == "" {
		image = "/og-default.png"
	}
	merged.Images = []head.Image{{URL: image, Alt: workspace.Name}}
	head.Merge(r, merged)
}
