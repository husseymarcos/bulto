// Package catalogwrite is the one place that writes catalog rows:
// products, packaging tiers, prices, and categories, always scoped to a
// single workspace.
//
// Rows from a file go through a Batch, which decides every change in one
// place whether it writes them together or one by one. The editor uses the
// Save and Set methods, which replace a whole record.
//
// A Writer never opens a transaction or takes a lock itself (ApplyRows
// opens its own). Callers run it inside the transaction that already
// serializes workspace writes.
package catalogwrite

import (
	"errors"
	"fmt"

	"go.laravel.com/model"
	"go.laravel.com/str"
)

var (
	ErrSKUInUse           = errors.New("catalogwrite: SKU already in use in this workspace")
	ErrCategoryNotFound   = errors.New("catalogwrite: category not found in this workspace")
	ErrCategoryName       = errors.New("catalogwrite: category has no usable name")
	ErrCategoryInUse      = errors.New("catalogwrite: products still use this category")
	ErrSlugInUse          = errors.New("catalogwrite: category slug already in use in this workspace")
	ErrPriceListNotFound  = errors.New("catalogwrite: price list not found in this workspace")
	ErrNegativePrice      = errors.New("catalogwrite: price must not be negative")
	ErrPriceTooLarge      = errors.New("catalogwrite: price over maximum")
	ErrTierNotOnProduct   = errors.New("catalogwrite: tier does not belong to this product")
	ErrDuplicateTierLabel = errors.New("catalogwrite: another tier on this product has that label")
)

// Error describes why SetTiers rejected one input tier. Kind identifies
// the broken rule (match with errors.Is); Index is the input position.
type Error struct {
	Kind  error
	Index int
}

func (e *Error) Error() string {
	return fmt.Sprintf("catalogwrite: tier %d: %v", e.Index, e.Kind)
}

func (e *Error) Unwrap() error { return e.Kind }

// Slug is the one slug implementation for names that become slugs:
// transliterated to ASCII, lowercased, words joined by hyphens.
func Slug(name string) string {
	return str.Slug(str.ASCII(name))
}

// Writer writes catalog rows for one workspace. The zero value is not
// usable; build one with New.
type Writer struct {
	workspaceID int64
}

func New(workspaceID int64) Writer {
	return Writer{workspaceID: workspaceID}
}

func scoped[T any](workspaceID int64) *model.Builder[T] {
	return model.Query[T]().WhereEq("workspace_id", workspaceID)
}
