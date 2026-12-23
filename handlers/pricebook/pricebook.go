package pricebook

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/internal/chunk"
	"app/models"
	"app/offers"
	"app/services"
)

type listFilter struct {
	PriceListID int64 `json:"price_list_id"`
}

func (f *listFilter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.PriceListID, rule.Min(0)))
}

// Index is the read-only price book: every active product as one price list
// prices it, for looking up a price without opening a share link. Any member
// may read it, since any member may already share any list of the workspace.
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
		"workspace": access.Workspace, "lists": lists, "list": nil, "products": []offers.Product{},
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
	page, err := services.From(r).CatalogPages.PriceBook(r, access.Workspace, *list)
	if err != nil {
		return web.Fail(err)
	}
	props["list"] = list
	return chunk.Render(r, "Admin/PriceBook", props, "products", page.Products())
}
