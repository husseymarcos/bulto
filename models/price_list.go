package models

import (
	"time"

	"go.laravel.com/auth"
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

func ViewPriceList(priceList *PriceList) auth.Ability[User] {
	return memberOf(priceList.WorkspaceID)
}

func CreatePriceList(workspace *Workspace) auth.Ability[User] {
	return adminOf(workspace.ID)
}

func UpdatePriceList(priceList *PriceList) auth.Ability[User] {
	return adminOf(priceList.WorkspaceID)
}

func DeletePriceList(priceList *PriceList) auth.Ability[User] {
	return adminOf(priceList.WorkspaceID)
}

// PriceListItem prices one unit of a packaging tier, in minor units of the
// price list's currency.
type PriceListItem struct {
	ID              int64     `json:"id"`
	WorkspaceID     int64     `json:"workspace_id"`
	PriceListID     int64     `json:"price_list_id"`
	PackagingTierID int64     `json:"packaging_tier_id"`
	UnitPriceCents  int64     `json:"unit_price_cents"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	PriceList     *PriceList     `json:"price_list,omitzero" model:"belongs_to"`
	PackagingTier *PackagingTier `json:"packaging_tier,omitzero" model:"belongs_to"`
}

func ManagePriceListItem(item *PriceListItem) auth.Ability[User] {
	return adminOf(item.WorkspaceID)
}
