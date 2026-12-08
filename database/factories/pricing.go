package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var PriceList = factory.New(func(fake *factory.Faker) models.PriceList {
	return models.PriceList{
		Name:       "Lista " + fake.Word(),
		Currency:   models.ARS,
		ShowPrices: true,
	}
}).For("workspace", Workspace)

// PriceListItem prices a new tier in a new price list. Both parents must share
// a workspace, so create it with .Recycle(workspace) or pass both with For.
var PriceListItem = factory.New(func(fake *factory.Faker) models.PriceListItem {
	return models.PriceListItem{UnitPriceCents: int64(fake.Number(100, 500_000))}
}).For("price_list", PriceList).For("packaging_tier", PackagingTier).AfterMaking(func(item *models.PriceListItem) {
	if item.PriceList != nil {
		item.WorkspaceID = item.PriceList.WorkspaceID
	}
})
