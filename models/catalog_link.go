package models

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/model"
)

type LinkScope string

const (
	ScopeFull    LinkScope = "full"
	ScopeCurated LinkScope = "curated"
)

// CatalogLink is a private share link (/c/{token}) to a workspace's catalog,
// priced from one price list and attributed to the member who created it.
type CatalogLink struct {
	ID                int64      `json:"id"`
	WorkspaceID       int64      `json:"workspace_id"`
	CreatedByMemberID int64      `json:"created_by_member_id"`
	PriceListID       int64      `json:"price_list_id"`
	Token             string     `json:"token"`
	Title             string     `json:"title"`
	ClientLabel       *string    `json:"client_label"`
	PinHash           *string    `json:"-"`
	Scope             LinkScope  `json:"scope"`
	ExpiresAt         *time.Time `json:"expires_at"`
	Active            bool       `json:"active"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	Workspace       *Workspace           `json:"workspace,omitzero" model:"belongs_to"`
	CreatedByMember *WorkspaceMember     `json:"created_by_member,omitzero" model:"belongs_to"`
	PriceList       *PriceList           `json:"price_list,omitzero" model:"belongs_to"`
	LinkProducts    []CatalogLinkProduct `json:"link_products,omitzero" model:"has_many,foreign_key=catalog_link_id"`
	Products        []Product            `json:"products,omitzero" model:"belongs_to_many,table=catalog_link_products"`
	QuoteRequests   []QuoteRequest       `json:"quote_requests,omitzero" model:"has_many"`
	CatalogEvents   []CatalogEvent       `json:"catalog_events,omitzero" model:"has_many"`
}

// AvailableAt reports whether buyers can open the link at t: it must be
// active and, when an expiry is set, not yet expired.
func (l CatalogLink) AvailableAt(t time.Time) bool {
	return l.Active && (l.ExpiresAt == nil || l.ExpiresAt.After(t))
}

// CatalogLinksVisibleTo limits a query to the links a member may see: every
// link in the workspace for admins, and only their own links for reps.
func CatalogLinksVisibleTo(member WorkspaceMember) func(*model.Builder[CatalogLink]) *model.Builder[CatalogLink] {
	return func(q *model.Builder[CatalogLink]) *model.Builder[CatalogLink] {
		q = q.WhereEq("workspace_id", member.WorkspaceID)
		if !member.IsAdmin() {
			q = q.WhereEq("created_by_member_id", member.ID)
		}

		return q
	}
}

func CreateCatalogLink(workspace *Workspace) auth.Ability[User] {
	return memberOf(workspace.ID)
}

func ViewCatalogLink(link *CatalogLink) auth.Ability[User] {
	return adminOrMember(link.WorkspaceID, link.CreatedByMemberID)
}

func UpdateCatalogLink(link *CatalogLink) auth.Ability[User] {
	return adminOrMember(link.WorkspaceID, link.CreatedByMemberID)
}

func DeleteCatalogLink(link *CatalogLink) auth.Ability[User] {
	return adminOrMember(link.WorkspaceID, link.CreatedByMemberID)
}

// CatalogLinkProduct is a product picked for a curated link.
type CatalogLinkProduct struct {
	ID            int64 `json:"id"`
	WorkspaceID   int64 `json:"workspace_id"`
	CatalogLinkID int64 `json:"catalog_link_id"`
	ProductID     int64 `json:"product_id"`
	SortOrder     int64 `json:"sort_order"`

	CatalogLink *CatalogLink `json:"catalog_link,omitzero" model:"belongs_to"`
	Product     *Product     `json:"product,omitzero" model:"belongs_to"`
}
