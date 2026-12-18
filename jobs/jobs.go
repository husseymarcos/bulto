package jobs

import "app/productimages"

var All = []any{
	ImportCatalog{},
	productimages.OptimizeProductImage{},
}
