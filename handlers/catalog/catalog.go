package catalog

import (
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/cookie"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/catalog"
	"app/models"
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
	link, workspace, priceList, ok, err := Available(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	locked := link.PinHash != nil && !Unlocked(r, link)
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
		products, err := buyerProducts(r, link, priceList)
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
	if !locked && link.PinHash != nil {
		// Buyers who unlocked through the session before the beacon
		// existed hold no unlock cookie yet; issue it here so their
		// product views keep recording.
		resp = resp.WithCookie(cookie.Session(unlockCookieName(link), *link.PinHash))
	}
	// Every catalog visit carries the buyer session cookie the analytics
	// beacon deduplicates on.
	return ensureBuyerCookie(r, resp)
}

func Unlock(r *web.Request) *web.Response {
	link, _, _, ok, err := Available(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if link.PinHash == nil {
		return web.RedirectRoute("catalog.show", "token", link.Token)
	}
	form, err := r.Validate[unlockForm]()
	if err != nil {
		return web.Fail(err)
	}
	if !hash.Check(form.Pin, *link.PinHash) {
		return web.Fail(Invalid("pin", "PIN incorrecto."))
	}
	// Store the current hash so changing or clearing the PIN relocks the
	// link for sessions that unlocked under the old PIN. The cookie mirrors
	// it for the session-free analytics beacon, which cannot read the
	// session without aging its flash data (see routes/web.go).
	r.Session().Put(unlockKey(link), *link.PinHash)
	return web.RedirectRoute("catalog.show", "token", link.Token).
		WithCookie(cookie.Session(unlockCookieName(link), *link.PinHash))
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

func Invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

func unlockKey(link models.CatalogLink) string {
	return fmt.Sprintf("catalog_unlock_%d", link.ID)
}

func unlockCookieName(link models.CatalogLink) string {
	return fmt.Sprintf("bulto_unlock_%d", link.ID)
}

func Unlocked(r *web.Request, link models.CatalogLink) bool {
	if link.PinHash == nil {
		return true
	}
	value, ok := r.Session().Value[string](unlockKey(link))
	return ok && link.PinHash != nil && value == *link.PinHash
}

// Available loads the link for the route token and reports whether buyers
// may open it right now.
func Available(r *web.Request) (models.CatalogLink, models.Workspace, models.PriceList, bool, error) {
	var link models.CatalogLink
	var workspace models.Workspace
	var priceList models.PriceList
	link, err := model.Query[models.CatalogLink]().
		WhereEq("token", r.PathValue("token")).With("workspace").With("price_list").First(r)
	if db.IsNotFound(err) {
		return link, workspace, priceList, false, nil
	}
	if err != nil {
		return link, workspace, priceList, false, err
	}
	if !link.AvailableAt(time.Now()) || link.Workspace == nil || link.PriceList == nil {
		return link, workspace, priceList, false, nil
	}
	return link, *link.Workspace, *link.PriceList, true, nil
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

type buyerTier struct {
	ID             int64   `json:"id"`
	Label          string  `json:"label"`
	UnitsPerPack   int64   `json:"units_per_pack"`
	MinPacks       int64   `json:"min_packs"`
	UnitPriceCents *string `json:"unit_price_cents"`
	Hidden         bool    `json:"hidden"`
}

type buyerProduct struct {
	ID          int64       `json:"id"`
	CategoryID  *int64      `json:"category_id"`
	SKU         string      `json:"sku"`
	Name        string      `json:"name"`
	Description *string     `json:"description"`
	StockStatus string      `json:"stock_status"`
	ThumbURL    *string     `json:"thumb_url"`
	Tiers       []buyerTier `json:"tiers"`
}

func buyerProducts(r *web.Request, link models.CatalogLink, priceList models.PriceList) ([]buyerProduct, error) {
	products, err := catalogProducts(r, link)
	if err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return []buyerProduct{}, nil
	}
	ids := make([]int64, 0, len(products))
	for _, product := range products {
		ids = append(ids, product.ID)
	}
	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", link.WorkspaceID).WhereIn("product_id", ids).
		OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	tierIDs := make([]int64, 0, len(tiers))
	for _, tier := range tiers {
		tierIDs = append(tierIDs, tier.ID)
	}
	prices := map[int64]int64{}
	if len(tierIDs) > 0 {
		items, err := model.Query[models.PriceListItem]().
			WhereEq("workspace_id", link.WorkspaceID).WhereEq("price_list_id", priceList.ID).
			WhereIn("packaging_tier_id", tierIDs).Get(r)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			prices[item.PackagingTierID] = item.UnitPriceCents
		}
	}
	thumbs, err := firstThumbs(r, link.WorkspaceID, ids)
	if err != nil {
		return nil, err
	}

	resolved := catalog.PriceList{
		Name: priceList.Name, Currency: catalog.Currency(priceList.Currency),
		ShowPrices: priceList.ShowPrices, UnitCents: prices,
	}
	tiersByProduct := make(map[int64][]buyerTier, len(products))
	for _, tier := range tiers {
		price, err := resolved.Lookup(tier.ID)
		if err != nil {
			continue
		}
		row := buyerTier{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack,
			MinPacks: tier.MinPacks, Hidden: price.Hidden,
		}
		if !price.Hidden {
			cents := fmt.Sprint(price.UnitPrice.Cents)
			row.UnitPriceCents = &cents
		}
		tiersByProduct[tier.ProductID] = append(tiersByProduct[tier.ProductID], row)
	}

	out := make([]buyerProduct, 0, len(products))
	for _, product := range products {
		row := buyerProduct{
			ID: product.ID, CategoryID: product.CategoryID, SKU: product.SKU, Name: product.Name,
			Description: product.Description, StockStatus: string(product.StockStatus),
			ThumbURL: thumbs[product.ID], Tiers: tiersByProduct[product.ID],
		}
		if row.Tiers == nil {
			row.Tiers = []buyerTier{}
		}
		out = append(out, row)
	}
	return out, nil
}

type buyerCategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// buyerCategories lists only the categories that have a product on this
// link, so buyers never see empty filters.
func buyerCategories(r *web.Request, link models.CatalogLink, products []buyerProduct) ([]buyerCategory, error) {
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
	rows, err := model.Query[models.Category]().WhereEq("workspace_id", link.WorkspaceID).
		WhereIn("id", ids).OrderBy("sort_order").OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	out := make([]buyerCategory, 0, len(rows))
	for _, row := range rows {
		out = append(out, buyerCategory{ID: row.ID, Name: row.Name})
	}
	return out, nil
}

func catalogProducts(r *web.Request, link models.CatalogLink) ([]models.Product, error) {
	base := model.Query[models.Product]().WhereEq("workspace_id", link.WorkspaceID).WhereEq("active", true)
	if link.Scope == models.ScopeFull {
		return base.OrderBy("sort_order").OrderBy("id").Get(r)
	}
	picks, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", link.WorkspaceID).WhereEq("catalog_link_id", link.ID).
		OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	if len(picks) == 0 {
		return []models.Product{}, nil
	}
	ids := make([]int64, 0, len(picks))
	for _, pick := range picks {
		ids = append(ids, pick.ProductID)
	}
	rows, err := base.WhereIn("id", ids).Get(r)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Product, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]models.Product, 0, len(picks))
	for _, pick := range picks {
		if product, found := byID[pick.ProductID]; found {
			ordered = append(ordered, product)
		}
	}
	return ordered, nil
}

func firstThumbs(r *web.Request, workspaceID int64, productIDs []int64) (map[int64]*string, error) {
	thumbs := make(map[int64]*string, len(productIDs))
	if len(productIDs) == 0 {
		return thumbs, nil
	}
	images, err := model.Query[models.ProductImage]().
		WhereEq("workspace_id", workspaceID).WhereIn("product_id", productIDs).
		OrderBy("sort_order").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	disk := storage.Use("public")
	for _, image := range images {
		if _, done := thumbs[image.ProductID]; done {
			continue
		}
		path := image.StoragePath
		if image.ThumbPath != nil && *image.ThumbPath != "" {
			path = *image.ThumbPath
		}
		url, err := disk.URL(r, path)
		if err != nil {
			return nil, err
		}
		thumbs[image.ProductID] = &url
	}
	return thumbs, nil
}
