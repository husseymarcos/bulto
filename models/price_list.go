package models

import (
	"time"
)

type PriceList struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspace_id"`
	Name        string    `json:"name"`
	Currency    Currency  `json:"currency"`
	ShowPrices  bool      `json:"show_prices"`
	IsDefault   bool      `json:"is_default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Workspace      *Workspace      `json:"workspace,omitzero" model:"belongs_to"`
	PriceListItems []PriceListItem `json:"price_list_items,omitzero" model:"has_many"`
}

// PriceListItem prices a packaging tier, in minor units of the price list's
// currency. PackPriceCents is set when the whole pack has a closed price; it is
// what a pack costs, and UnitPriceCents is then only that price divided and
// rounded (see catalog.UnitFromPack). Otherwise a pack costs its units.
type PriceListItem struct {
	ID              int64     `json:"id"`
	WorkspaceID     int64     `json:"workspace_id"`
	PriceListID     int64     `json:"price_list_id"`
	PackagingTierID int64     `json:"packaging_tier_id"`
	UnitPriceCents  int64     `json:"unit_price_cents"`
	PackPriceCents  *int64    `json:"pack_price_cents"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	PriceList     *PriceList     `json:"price_list,omitzero" model:"belongs_to"`
	PackagingTier *PackagingTier `json:"packaging_tier,omitzero" model:"belongs_to"`
}
