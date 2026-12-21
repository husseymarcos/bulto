package models

import (
	"context"
	"time"

	"go.laravel.com/db"
)

type Currency string

const (
	USD Currency = "USD"
	ARS Currency = "ARS"
)

type Workspace struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Slug            string     `json:"slug"`
	DefaultCurrency Currency   `json:"default_currency"`
	WhatsappDefault *string    `json:"whatsapp_default"`
	LogoPath        *string    `json:"logo_path"`
	BrandColor      *string    `json:"brand_color"`
	OnboardedAt     *time.Time `json:"onboarded_at"`
	CatalogVersion  int64      `json:"-"`
	// ReferredByWorkspaceID is the workspace whose catalog brought this one in.
	ReferredByWorkspaceID *int64    `json:"-"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`

	Members      []WorkspaceMember `json:"members,omitzero" model:"has_many"`
	Categories   []Category        `json:"categories,omitzero" model:"has_many"`
	Products     []Product         `json:"products,omitzero" model:"has_many"`
	PriceLists   []PriceList       `json:"price_lists,omitzero" model:"has_many"`
	CatalogLinks []CatalogLink     `json:"catalog_links,omitzero" model:"has_many"`
}

// BumpCatalogVersion increments a workspace's catalog_version in place so
// cached buyer catalog pages across every process sharing the database
// invalidate on the next request.
func BumpCatalogVersion(ctx context.Context, workspaceID int64) error {
	_, err := db.Table("workspaces").WhereEq("id", workspaceID).
		Update(ctx, db.Values{"catalog_version": db.Raw("catalog_version + 1")})
	return err
}
