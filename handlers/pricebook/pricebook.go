package pricebook

import (
	"net/http"
	"net/url"
	"strconv"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogsearch"
	"app/handlers/admin"
	"app/models"
	"app/offers"
)

const perPage = 50

type listFilter struct {
	PriceListID int64  `json:"price_list_id"`
	Query       string `json:"q"`
}

func (f *listFilter) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.PriceListID, rule.Min(0)),
		rule.Field(&f.Query, rule.Max(catalogsearch.MaxLength)),
	)
}

// productPage is one page of priced products for the selected list, in the
// shape the admin Pagination component renders.
type productPage struct {
	Data        []offers.Product `json:"data"`
	PrevPageURL *string          `json:"prev_page_url"`
	NextPageURL *string          `json:"next_page_url"`
}

func emptyPage() productPage {
	return productPage{Data: []offers.Product{}}
}

func pageURL(raw string) *string {
	if raw == "" {
		return nil
	}
	return &raw
}

// Index is the read-only price book: one page of the workspace's active
// products as one price list prices them, for looking up a price without
// opening a share link. Any member may read it, since any member may
// already share any list of the workspace. Search and paging happen on
// the server, so a visit ships a page of products, not the catalog.
func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	var filter listFilter
	if err := r.QueryInto(&filter); err != nil {
		return web.Fail(err)
	}
	lists, err := admin.Scoped[models.PriceList](access).
		OrderByDesc("is_default").OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{
		"workspace": access.Workspace, "lists": lists, "list": nil,
		"products": emptyPage(), "search": filter.Query,
	}
	var list *models.PriceList
	for i := range lists {
		if filter.PriceListID == 0 || lists[i].ID == filter.PriceListID {
			list = &lists[i]
			break
		}
	}
	if list == nil {
		if filter.PriceListID != 0 {
			return web.Abort(http.StatusNotFound)
		}
		return inertia.Render("Admin/PriceBook", props)
	}

	query := admin.Scoped[models.Product](access).WhereEq("active", true)
	query, err = catalogsearch.Filter(r, query, access.Workspace.ID, filter.Query)
	if err != nil {
		return web.Fail(err)
	}
	// Only the page's IDs are consumed (ProductsForIDs refetches priced
	// rows below), so paginate ids instead of full product rows.
	page, err := query.OrderBy("sort_order").OrderBy("id").Select("id").
		SimplePaginate[models.Product](r, r.Page(perPage))
	if err != nil {
		return web.Fail(err)
	}
	page = page.Appends(url.Values{
		"price_list_id": {strconv.FormatInt(list.ID, 10)},
		"q":             {filter.Query},
	})

	ids := make([]int64, 0, len(page.Items()))
	for _, product := range page.Items() {
		ids = append(ids, product.ID)
	}
	priced, err := offers.ForPriceList(*list).ProductsForIDs(r, ids)
	if err != nil {
		return web.Fail(err)
	}

	props["list"] = list
	props["products"] = productPage{
		Data:        priced,
		PrevPageURL: pageURL(page.PreviousPageURL()),
		NextPageURL: pageURL(page.NextPageURL()),
	}
	return inertia.Render("Admin/PriceBook", props)
}
