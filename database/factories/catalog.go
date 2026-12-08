package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var Category = factory.New(func(fake *factory.Faker) models.Category {
	return models.Category{
		Name: fake.Word(),
		Slug: fake.Unique().Slug(),
	}
}).For("workspace", Workspace)

// Product makes an active, uncategorized product. With For("category", ...)
// it joins the category's workspace.
var Product = factory.New(func(fake *factory.Faker) models.Product {
	return models.Product{
		SKU:         fake.Unique().Alphanumeric(10),
		Name:        fake.Words(3),
		StockStatus: models.InStock,
		Active:      true,
	}
}).For("workspace", Workspace).AfterMaking(func(product *models.Product) {
	if product.Category != nil {
		product.WorkspaceID = product.Category.WorkspaceID
	}
})

var ProductImage = factory.New(func(fake *factory.Faker) models.ProductImage {
	return models.ProductImage{StoragePath: "products/" + fake.UUID() + ".jpg"}
}).For("product", Product).AfterMaking(func(image *models.ProductImage) {
	if image.Product != nil {
		image.WorkspaceID = image.Product.WorkspaceID
	}
})

// PackagingTier makes a single-unit tier.
var PackagingTier = factory.New(func(_ *factory.Faker) models.PackagingTier {
	return models.PackagingTier{Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}
}).For("product", Product).AfterMaking(func(tier *models.PackagingTier) {
	if tier.Product != nil {
		tier.WorkspaceID = tier.Product.WorkspaceID
	}
})

func Units(label string, unitsPerPack, minPacks int64) func(*factory.Faker, *models.PackagingTier) {
	return func(_ *factory.Faker, tier *models.PackagingTier) {
		tier.Label = label
		tier.UnitsPerPack = unitsPerPack
		tier.MinPacks = minPacks
	}
}
