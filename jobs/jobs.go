package jobs

import (
	"app/catalogimport"
	"app/productimages"
)

var All = []any{
	catalogimport.ImportCatalog{},
	productimages.OptimizeProductImage{},
}
