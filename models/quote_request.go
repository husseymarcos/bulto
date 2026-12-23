package models

import (
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type QuoteStatus string

const (
	QuoteNew       QuoteStatus = "new"
	QuoteContacted QuoteStatus = "contacted"
	QuoteClosed    QuoteStatus = "closed"
)

// QuoteItem snapshots one cart line as the buyer saw it, so later catalog or
// price edits don't rewrite a submitted quote.
type QuoteItem struct {
	ProductID       int64  `json:"product_id"`
	PackagingTierID int64  `json:"packaging_tier_id"`
	SKU             string `json:"sku"`
	Name            string `json:"name"`
	TierLabel       string `json:"tier_label"`
	UnitsPerPack    int64  `json:"units_per_pack"`
	Packs           int64  `json:"packs"`
	UnitPriceCents  int64  `json:"unit_price_cents"`
	LineTotalCents  int64  `json:"line_total_cents"`
	PricesHidden    bool   `json:"prices_hidden"`
}

type QuoteRequest struct {
	ID            int64                `json:"id"`
	WorkspaceID   int64                `json:"workspace_id"`
	CatalogLinkID int64                `json:"catalog_link_id"`
	RepMemberID   int64                `json:"rep_member_id"`
	BuyerName     string               `json:"buyer_name"`
	BuyerPhone    string               `json:"buyer_phone"`
	BuyerNote     *string              `json:"buyer_note"`
	Currency      Currency             `json:"currency"`
	TotalCents    int64                `json:"total_cents"`
	Items         db.JSON[[]QuoteItem] `json:"items" db:"items_json"`
	Status        QuoteStatus          `json:"status"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`

	Workspace   *Workspace       `json:"workspace,omitzero" model:"belongs_to"`
	CatalogLink *CatalogLink     `json:"catalog_link,omitzero" model:"belongs_to"`
	RepMember   *WorkspaceMember `json:"rep_member,omitzero" model:"belongs_to"`
}

// Priced reports whether the quote carries a total. One sent from a list with
// hidden prices has none, and neither does one whose prices are all zero: both
// still wait for the rep to quote them.
func (q QuoteRequest) Priced() bool {
	return QuotePriced(q.TotalCents)
}

// QuotePriced is Priced for readers that load only the total. The daily rollup
// triggers apply the same rule in SQL.
func QuotePriced(totalCents int64) bool {
	return totalCents > 0
}

// BuyerName is who sent a quote: the name they gave, or else the client the
// share link was made for, or "" when neither names anybody.
func BuyerName(given string, clientLabel *string) string {
	if name := strings.TrimSpace(given); name != "" {
		return name
	}
	if clientLabel != nil {
		return strings.TrimSpace(*clientLabel)
	}
	return ""
}

// QuoteRequestsVisibleTo limits a query to the quotes a member may see: every
// quote in the workspace for admins, and only quotes attributed to them for reps.
func QuoteRequestsVisibleTo(member WorkspaceMember) func(*model.Builder[QuoteRequest]) *model.Builder[QuoteRequest] {
	return func(q *model.Builder[QuoteRequest]) *model.Builder[QuoteRequest] {
		q = q.WhereEq("workspace_id", member.WorkspaceID)
		if !member.IsAdmin() {
			q = q.WhereEq("rep_member_id", member.ID)
		}

		return q
	}
}
