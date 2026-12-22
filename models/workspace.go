package models

import (
	"time"
)

type Currency string

const (
	USD Currency = "USD"
	ARS Currency = "ARS"
)

type Workspace struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Slug            string   `json:"slug"`
	DefaultCurrency Currency `json:"default_currency"`
	WhatsappDefault *string  `json:"whatsapp_default"`
	// LogoPath is the logo on the public disk; companylogo writes it with its
	// size and resolves its URL.
	LogoPath    *string    `json:"-"`
	LogoWidth   *int64     `json:"-"`
	LogoHeight  *int64     `json:"-"`
	BrandColor  *string    `json:"brand_color"`
	OnboardedAt *time.Time `json:"onboarded_at"`
	// CatalogVersion moves whenever a row of the buyer catalog changes.
	// Database triggers write it; Go code only reads it.
	CatalogVersion int64 `json:"-"`
	// ReferredByWorkspaceID is the workspace whose catalog brought this one in.
	ReferredByWorkspaceID *int64 `json:"-"`
	// SignupSource and SignupPlacement are the app that sent this account
	// here and the spot in it that held the link.
	SignupSource    *string   `json:"-"`
	SignupPlacement *string   `json:"-"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Members      []WorkspaceMember `json:"members,omitzero" model:"has_many"`
	Categories   []Category        `json:"categories,omitzero" model:"has_many"`
	Products     []Product         `json:"products,omitzero" model:"has_many"`
	PriceLists   []PriceList       `json:"price_lists,omitzero" model:"has_many"`
	CatalogLinks []CatalogLink     `json:"catalog_links,omitzero" model:"has_many"`
}
