package models

import (
	"time"

	"go.laravel.com/db"
)

type EventType string

const (
	EventLinkOpen    EventType = "link_open"
	EventProductView EventType = "product_view"
	EventAddToCart   EventType = "add_to_cart"
	EventQuoteSubmit EventType = "quote_submit"
	EventSearch      EventType = "search"
)

// CatalogEvent is an append-only buyer-intent signal from a public catalog
// link. Who may read it follows the link.
type CatalogEvent struct {
	ID            int64                      `json:"id"`
	WorkspaceID   int64                      `json:"workspace_id"`
	CatalogLinkID int64                      `json:"catalog_link_id"`
	ProductID     *int64                     `json:"product_id"`
	EventType     EventType                  `json:"event_type"`
	SessionHash   string                     `json:"session_hash"`
	Metadata      db.JSON[map[string]string] `json:"metadata" db:"metadata_json"`
	OccurredAt    time.Time                  `json:"occurred_at"`

	CatalogLink *CatalogLink `json:"catalog_link,omitzero" model:"belongs_to"`
	Product     *Product     `json:"product,omitzero" model:"belongs_to"`
}
