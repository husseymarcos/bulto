package links

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

// linkForm is the create/edit payload for a share link. Pin is a pointer so
// updates can tell "keep the current PIN" (null) from "set a new one"
// (non-empty); ClearPin removes it. ExpiresAt arrives as RFC 3339 from the
// page's datetime input conversion.
type linkForm struct {
	Title       string           `json:"title"`
	ClientLabel *string          `json:"client_label"`
	PriceListID int64            `json:"price_list_id"`
	Scope       models.LinkScope `json:"scope"`
	ProductIDs  []int64          `json:"product_ids"`
	Pin         *string          `json:"pin"`
	ClearPin    *bool            `json:"clear_pin"`
	ExpiresAt   *string          `json:"expires_at"`
	Active      *bool            `json:"active"`
}

func (f *linkForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.ClientLabel, rule.Max(255)),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
		rule.Field(&f.Scope, rule.Required, rule.In(models.ScopeFull, models.ScopeCurated)),
		rule.Field(&f.Pin, rule.Min(4), hash.Password),
		rule.Field(&f.Active, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	links, err := access.Links().With("price_list").With("created_by_member").
		OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return page(r, access, nil, links)
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	link, err := access.LinkFromRoute(r, "link")
	if err != nil {
		return web.Fail(err)
	}
	return page(r, access, &link, nil)
}

// Destroy revokes the link: it stays in the workspace (history and quote
// attribution survive) but buyers get a 404. The edit form can reactivate it.
func Destroy(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Transaction(r, func(r *web.Request) error {
		link, err := access.LinkFromRoute(r, "link")
		if err != nil {
			return err
		}
		return model.Update(r, &link, db.Values{"active": false})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.links.index", "workspace", workspace.ID).With("status", "Enlace revocado.")
}

func Store(r *web.Request) *web.Response {
	return save(r, true)
}

func Update(r *web.Request) *web.Response {
	return save(r, false)
}

func save(r *web.Request, creating bool) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Transaction(r, func(r *web.Request) error {
		link := models.CatalogLink{WorkspaceID: workspace.ID}
		if !creating {
			existing, err := access.LinkFromRoute(r, "link")
			if err != nil {
				return err
			}
			link = existing
		}
		form, err := r.Validate[linkForm]()
		if err != nil {
			return err
		}
		return apply(r, access, &link, form, creating)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.links.index", "workspace", workspace.ID).With("status", "Enlace guardado.")
}

func apply(ctx context.Context, access admin.Access, link *models.CatalogLink, form linkForm, creating bool) error {
	found, err := admin.Scoped[models.PriceList](access).WhereEq("id", form.PriceListID).Exists(ctx)
	if err != nil {
		return err
	}
	if !found {
		return admin.Invalid("price_list_id", "Elegí una lista de precios de esta empresa.")
	}
	expiresAt, err := parseExpiry(form.ExpiresAt, link.ExpiresAt)
	if err != nil {
		return admin.Invalid("expires_at", "Ingresá una fecha de vencimiento válida y futura.")
	}
	productIDs, err := pickedProducts(ctx, access, form)
	if err != nil {
		return err
	}
	pinHash, pinTouched, err := pinHashFor(ctx, form, creating, link.PinHash)
	if err != nil {
		return err
	}

	if creating {
		link.CreatedByMemberID = access.Member.ID
		link.PriceListID = form.PriceListID
		link.Title = form.Title
		link.ClientLabel = form.ClientLabel
		link.Scope = form.Scope
		link.PinHash = pinHash
		link.ExpiresAt = expiresAt
		link.Active = *form.Active
		if err := CreateWithToken(ctx, link); err != nil {
			return err
		}
	} else {
		values := db.Values{
			"price_list_id": form.PriceListID, "title": form.Title, "client_label": form.ClientLabel,
			"scope": form.Scope, "expires_at": expiresAt, "active": *form.Active,
		}
		if pinTouched {
			values["pin_hash"] = pinHash
		}
		if err := model.Update(ctx, link, values); err != nil {
			return err
		}
	}
	return replacePicks(ctx, access, *link, productIDs)
}

func pickedProducts(ctx context.Context, access admin.Access, form linkForm) ([]int64, error) {
	if form.Scope != models.ScopeCurated {
		return nil, nil
	}
	seen := make(map[int64]bool, len(form.ProductIDs))
	ids := make([]int64, 0, len(form.ProductIDs))
	for _, id := range form.ProductIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) < 5 || len(ids) > 20 {
		return nil, admin.Invalid("product_ids", "Elegí entre 5 y 20 productos para la selección.")
	}
	for _, id := range ids {
		found, err := admin.Scoped[models.Product](access).
			WhereEq("id", id).WhereEq("active", true).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, admin.Invalid("product_ids", "Todos los productos deben estar activos en esta empresa.")
		}
	}
	return ids, nil
}

func replacePicks(ctx context.Context, access admin.Access, link models.CatalogLink, productIDs []int64) error {
	workspace := access.Workspace
	existing, err := admin.Scoped[models.CatalogLinkProduct](access).
		WhereEq("catalog_link_id", link.ID).Get(ctx)
	if err != nil {
		return err
	}
	for _, row := range existing {
		if err := model.Delete(ctx, &row); err != nil {
			return err
		}
	}
	for order, productID := range productIDs {
		row := models.CatalogLinkProduct{
			WorkspaceID: workspace.ID, CatalogLinkID: link.ID, ProductID: productID, SortOrder: int64(order),
		}
		if err := model.Create(ctx, &row); err != nil {
			return err
		}
	}
	return nil
}

func parseExpiry(raw *string, current *time.Time) (*time.Time, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, *raw); err == nil {
			if parsed.After(time.Now()) {
				return &parsed, nil
			}
			// Editing an already-expired link may keep its expiry; only
			// new or changed expiries must be in the future.
			if current != nil && parsed.Truncate(time.Minute).Equal(current.Truncate(time.Minute)) {
				return &parsed, nil
			}
			return nil, fmt.Errorf("expiry %s is not in the future", *raw)
		}
	}
	return nil, fmt.Errorf("expiry %q is not a date-time", *raw)
}

func pinHashFor(ctx context.Context, form linkForm, creating bool, current *string) (*string, bool, error) {
	if form.ClearPin != nil && *form.ClearPin {
		return nil, true, nil
	}
	if form.Pin == nil || *form.Pin == "" {
		if creating {
			return nil, true, nil
		}
		return current, false, nil
	}
	hashed, err := hash.Make(ctx, *form.Pin)
	if err != nil {
		return nil, false, err
	}
	return &hashed, true, nil
}

// CreateWithToken saves a new link under a fresh random token, retrying on
// the rare collision.
func CreateWithToken(ctx context.Context, link *models.CatalogLink) error {
	for attempt := 0; attempt < 5; attempt++ {
		token, err := newToken()
		if err != nil {
			return err
		}
		link.Token = token
		if err := model.Create(ctx, link); err != nil {
			exists, existsErr := model.Query[models.CatalogLink]().WhereEq("token", token).Exists(ctx)
			if existsErr == nil && exists {
				continue
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("catalog links: could not generate a unique token")
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// pickerProduct is the product-picker row the page renders: identity,
// label, and code only. Selecting just these columns keeps long
// descriptions and timestamps out of a payload that can hold thousands
// of products.
type pickerProduct struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	SKU  string `json:"sku"`
}

func page(r *web.Request, access admin.Access, link *models.CatalogLink, links any) *web.Response {
	workspace := access.Workspace
	lists, err := admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	products, err := admin.Scoped[models.Product](access).WhereEq("active", true).
		OrderBy("name").OrderBy("id").Select("id", "name", "sku").Get[pickerProduct](r)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{
		"workspace": workspace, "lists": lists, "products": products,
	}
	if links != nil {
		props["links"] = links
	}
	if link != nil {
		picks, err := admin.Scoped[models.CatalogLinkProduct](access).
			WhereEq("catalog_link_id", link.ID).OrderBy("sort_order").OrderBy("id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		productIDs := make([]int64, 0, len(picks))
		for _, pick := range picks {
			productIDs = append(productIDs, pick.ProductID)
		}
		props["link"] = *link
		props["link_has_pin"] = link.PinHash != nil
		props["link_product_ids"] = productIDs
	}
	return inertia.Render("Admin/Links", props)
}
