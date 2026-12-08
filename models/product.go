package models

import (
	"time"

	"go.laravel.com/auth"
)

type StockStatus string

const (
	InStock    StockStatus = "in_stock"
	LowStock   StockStatus = "low_stock"
	OutOfStock StockStatus = "out_of_stock"
)

type Product struct {
	ID          int64       `json:"id"`
	WorkspaceID int64       `json:"workspace_id"`
	CategoryID  *int64      `json:"category_id"`
	SKU         string      `json:"sku" db:"sku"`
	Name        string      `json:"name"`
	Description *string     `json:"description"`
	StockStatus StockStatus `json:"stock_status"`
	Active      bool        `json:"active"`
	SortOrder   int64       `json:"sort_order"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`

	Workspace      *Workspace      `json:"workspace,omitzero" model:"belongs_to"`
	Category       *Category       `json:"category,omitzero" model:"belongs_to"`
	ProductImages  []ProductImage  `json:"product_images,omitzero" model:"has_many"`
	PackagingTiers []PackagingTier `json:"packaging_tiers,omitzero" model:"has_many"`
}

func ViewProduct(product *Product) auth.Ability[User] {
	return memberOf(product.WorkspaceID)
}

func CreateProduct(workspace *Workspace) auth.Ability[User] {
	return adminOf(workspace.ID)
}

func UpdateProduct(product *Product) auth.Ability[User] {
	return adminOf(product.WorkspaceID)
}

func DeleteProduct(product *Product) auth.Ability[User] {
	return adminOf(product.WorkspaceID)
}

type ProductImage struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspace_id"`
	ProductID   int64     `json:"product_id"`
	StoragePath string    `json:"storage_path"`
	ThumbPath   *string   `json:"thumb_path"`
	SortOrder   int64     `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Product *Product `json:"product,omitzero" model:"belongs_to"`
}

func ManageProductImage(image *ProductImage) auth.Ability[User] {
	return adminOf(image.WorkspaceID)
}
