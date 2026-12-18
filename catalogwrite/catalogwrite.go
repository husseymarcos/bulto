// Package catalogwrite is the one place that writes catalog rows:
// products, packaging tiers, prices, and categories, always scoped to a
// single workspace.
//
// Import rows have exactly one writer: Batch.ApplyRows, which owns the
// per-row savepoint isolation. The single-row operations
// (EnsureCategory, UpsertProduct, UpsertTier) are thin wrappers over
// the same writeProduct/writeTier rules, and SetPrice and writePrice
// share the price-list module's limits, so a row lands identically
// however it arrived. The editor's full-replace
// operations (SaveProduct, SaveCategory, SetTiers) are separate by
// design — they replace every field, including clearing with nil — but
// they share validation and the deterministic tier-matching rule.
//
// A Writer never opens a transaction or takes a lock itself (ApplyRows
// opens only the per-row nested transactions its isolation needs).
// Callers run it inside the transaction that already serializes
// workspace writes: admin handlers inside admin.Write (which locks the
// workspace row and re-checks admin membership), and the import job
// inside a chunk transaction that takes the same workspace row lock.
// That keeps the job from racing admin edits without either side
// locking twice.
package catalogwrite

import (
	"errors"
	"fmt"

	"go.laravel.com/model"
	"go.laravel.com/str"
)

var (
	ErrSKUInUse          = errors.New("catalogwrite: SKU already in use in this workspace")
	ErrCategoryNotFound  = errors.New("catalogwrite: category not found in this workspace")
	ErrSlugInUse         = errors.New("catalogwrite: category slug already in use in this workspace")
	ErrPriceListNotFound = errors.New("catalogwrite: price list not found in this workspace")
	ErrTierNotFound      = errors.New("catalogwrite: packaging tier not found in this workspace")
	ErrNegativePrice     = errors.New("catalogwrite: price must not be negative")
	ErrPriceTooLarge     = errors.New("catalogwrite: price over maximum")
	ErrTierNotOnProduct  = errors.New("catalogwrite: tier does not belong to this product")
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
