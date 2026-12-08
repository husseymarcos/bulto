package models

import (
	"time"

	"go.laravel.com/auth"
)

type Currency string

const (
	USD Currency = "USD"
	ARS Currency = "ARS"
)

type Workspace struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Slug            string    `json:"slug"`
	DefaultCurrency Currency  `json:"default_currency"`
	WhatsappDefault *string   `json:"whatsapp_default"`
	LogoPath        *string   `json:"logo_path"`
	BrandColor      *string   `json:"brand_color"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Members      []WorkspaceMember `json:"members,omitzero" model:"has_many"`
	Categories   []Category        `json:"categories,omitzero" model:"has_many"`
	Products     []Product         `json:"products,omitzero" model:"has_many"`
	PriceLists   []PriceList       `json:"price_lists,omitzero" model:"has_many"`
	CatalogLinks []CatalogLink     `json:"catalog_links,omitzero" model:"has_many"`
}

func ViewWorkspace(workspace *Workspace) auth.Ability[User] {
	return memberOf(workspace.ID)
}

func UpdateWorkspace(workspace *Workspace) auth.Ability[User] {
	return adminOf(workspace.ID)
}
