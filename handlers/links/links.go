package links

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/models"
	"app/sharelinks"
)

// linkForm is the create/edit payload for a share link. Pin is a pointer so
// updates can tell "keep the current PIN" (null) from "set a new one"
// (non-empty); ClearPin removes it. ExpiresAt arrives as RFC 3339 from the
// page's datetime input conversion. The sharelinks module owns what the
// values mean; this handler only validates the shape and maps its errors.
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

func (f linkForm) input(memberID int64) sharelinks.Input {
	input := sharelinks.Input{
		Title: f.Title, ClientLabel: f.ClientLabel, PriceListID: f.PriceListID,
		Scope: f.Scope, ProductIDs: f.ProductIDs, Pin: f.Pin,
		ExpiresAt: f.ExpiresAt, Active: *f.Active, CreatedByMemberID: memberID,
	}
	if f.ClearPin != nil {
		input.ClearPin = *f.ClearPin
	}
	return input
}

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	pageNum := r.Page(30)
	loadLinks := inertia.Func(func(ctx context.Context) (any, error) {
		return listLinks(ctx, access, pageNum)
	})
	return page(r, access, nil, loadLinks)
}

// linkRow is one index row: the link plus its price list's name.
type linkRow struct {
	models.CatalogLink
	PriceListName *string `db:"price_list_name"`
}

// indexLink is the JSON shape served to the index: the link with a trimmed
// price_list summary (the page only renders its name).
type indexLink struct {
	models.CatalogLink
	PriceList *priceListSummary `json:"price_list,omitzero"`
}

type priceListSummary struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// listLinks loads one page of the member's visible links, newest first, with
// each link's price list name in the same query. The creator relation the
// index used to eager-load is not rendered, so it is no longer fetched.
func listLinks(ctx context.Context, access admin.Access, page pagination.Page) (*pagination.SimplePaginator[indexLink], error) {
	query := db.Table("catalog_links").
		WhereEq("catalog_links.workspace_id", access.Workspace.ID)
	if !access.Member.IsAdmin() {
		query = query.WhereEq("catalog_links.created_by_member_id", access.Member.ID)
	}
	rows, err := query.
		LeftJoinOn("price_lists", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_lists.id", "=", "catalog_links.price_list_id").
				WhereColumn("price_lists.workspace_id", "=", "catalog_links.workspace_id")
		}).
		Select("catalog_links.*", "price_lists.name as price_list_name").
		OrderByDesc("catalog_links.created_at").OrderByDesc("catalog_links.id").
		Limit(max(page.Size, 1) + 1).Offset(page.Offset()).
		Get[linkRow](ctx)
	if err != nil {
		return nil, err
	}
	return pagination.NewSimple(rows, page).Map(func(row linkRow) indexLink {
		item := indexLink{CatalogLink: row.CatalogLink}
		if row.PriceListName != nil {
			item.PriceList = &priceListSummary{ID: row.PriceListID, Name: *row.PriceListName}
		}
		return item
	}), nil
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

// Destroy revokes the link through the sharelinks module: it stays in the
// workspace (history and quote attribution survive) but buyers get a 404.
// The edit form can reactivate it. Revoke scopes its single update to the
// links this member may see, so another rep's (or workspace's) link
// answers 404 with no load first.
func Destroy(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	linkID, err := strconv.ParseInt(r.PathValue("link"), 10, 64)
	if err != nil {
		return web.Fail(&db.NotFoundError{Table: "catalog_links"})
	}
	workspace := access.Workspace
	links := sharelinks.New(workspace.ID)
	err = access.Transaction(r, func(r *web.Request) error {
		if err := links.Revoke(r, access.Member, linkID); err != nil {
			if errors.Is(err, sharelinks.ErrLinkNotFound) {
				return auth.DenyAsNotFound()
			}
			return err
		}
		return nil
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
	links := sharelinks.New(workspace.ID)
	err = access.Transaction(r, func(r *web.Request) error {
		var link models.CatalogLink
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
		input := form.input(access.Member.ID)
		if creating {
			_, err = links.Create(r, input)
		} else {
			_, err = links.Update(r, link, input)
		}
		if err != nil {
			return invalidFor(err)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.links.index", "workspace", workspace.ID).With("status", "Enlace guardado.")
}

// invalidFor maps sharelinks rule failures onto the form field the member
// must fix. Anything else passes through as-is.
func invalidFor(err error) error {
	switch {
	case errors.Is(err, sharelinks.ErrPriceListNotFound):
		return httperr.Invalid("price_list_id", "Elegí una lista de precios de esta empresa.")
	case errors.Is(err, sharelinks.ErrInvalidExpiry):
		return httperr.Invalid("expires_at", "Ingresá una fecha de vencimiento válida y futura.")
	case errors.Is(err, sharelinks.ErrPicksOutOfRange):
		return httperr.Invalid("product_ids", "Elegí entre 5 y 20 productos para la selección.")
	case errors.Is(err, sharelinks.ErrPicksUnavailable):
		return httperr.Invalid("product_ids", "Los productos que agregues deben estar activos en esta empresa.")
	}
	return err
}

// choicesFilter is the picker search the editor drives by partial reload:
// q narrows the page of choices and products_page walks it. products_page
// is its own parameter so it never collides with the links list's page.
type choicesFilter struct {
	Query string `json:"q"`
	Page  int    `json:"products_page"`
}

func (f *choicesFilter) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Query, rule.Max(sharelinks.MaxChoiceQueryLength)),
		rule.Field(&f.Page, rule.Min(0)),
	)
}

func page(r *web.Request, access admin.Access, link *models.CatalogLink, links inertia.Func) *web.Response {
	var filter choicesFilter
	if err := r.QueryInto(&filter); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	svc := sharelinks.New(workspace.ID)
	loadLists := inertia.Func(func(ctx context.Context) (any, error) {
		return admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(ctx)
	})
	props := inertia.Props{
		"workspace": workspace,
		"lists":     loadLists,
	}

	var (
		picksOnce sync.Once
		picks     []int64
		picksErr  error
	)
	loadPicks := func(ctx context.Context) ([]int64, error) {
		picksOnce.Do(func() {
			picks, picksErr = svc.Picks(ctx, link.ID)
		})
		return picks, picksErr
	}

	choices := func(ctx context.Context) (any, error) {
		if link == nil {
			return svc.ChoicesPage(ctx, nil, filter.Query, filter.Page)
		}
		stored, err := loadPicks(ctx)
		if err != nil {
			return nil, err
		}
		return svc.ChoicesPage(ctx, stored, filter.Query, filter.Page)
	}
	if link != nil && link.Scope == models.ScopeCurated {
		props["products"] = inertia.Func(choices)
	} else {
		props["products"] = inertia.Optional(choices)
	}
	if links != nil {
		props["links"] = links
	}
	if link != nil {
		props["link"] = *link
		props["link_has_pin"] = link.PinHash != nil
		props["link_product_ids"] = inertia.Func(func(ctx context.Context) (any, error) {
			return loadPicks(ctx)
		})
	}
	return inertia.Render("Admin/Links", props)
}
