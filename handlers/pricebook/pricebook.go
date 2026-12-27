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
	// Paginate the full offer rows (with each product's first image,
	// resolved by the same CASE offers selects) in one scan, so the
	// page needs no second product trip to refetch ids;
	// ProductsFromRows adds their tiers and prices in one more scan.
	page, err := query.OrderBy("sort_order").OrderBy("id").
		Select("id", "category_id", "sku", "name", "description", "stock_status").
		SelectRaw(`(select case when first_image.thumb_path is not null and first_image.thumb_path <> ''
			then first_image.thumb_path else first_image.storage_path end
			from product_images as first_image
			where first_image.workspace_id = products.workspace_id
			  and first_image.product_id = products.id
			order by first_image.sort_order asc, first_image.id asc limit 1) as image_path`).
		SimplePaginate[offers.ProductRow](r, r.Page(perPage))
	if err != nil {
		return web.Fail(err)
	}
	page = page.Appends(url.Values{
		"price_list_id": {strconv.FormatInt(list.ID, 10)},
		"q":             {filter.Query},
	})

	priced, err := offers.ForPriceList(*list).ProductsFromRows(r, page.Items())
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
