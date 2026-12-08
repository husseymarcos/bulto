package models

import (
	"time"

	"go.laravel.com/auth"
)

// PackagingTier is one way a product is sold, such as "Unidad", "Caja x12" or
// "Bulto x48": units_per_pack units per pack, at least min_packs packs.
type PackagingTier struct {
	ID           int64     `json:"id"`
	WorkspaceID  int64     `json:"workspace_id"`
	ProductID    int64     `json:"product_id"`
	Label        string    `json:"label"`
	UnitsPerPack int64     `json:"units_per_pack"`
	MinPacks     int64     `json:"min_packs"`
	SortOrder    int64     `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`

	Product        *Product        `json:"product,omitzero" model:"belongs_to"`
	PriceListItems []PriceListItem `json:"price_list_items,omitzero" model:"has_many"`
}

func ManagePackagingTier(tier *PackagingTier) auth.Ability[User] {
	return adminOf(tier.WorkspaceID)
}
