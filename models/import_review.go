package models

import "time"

// ImportReview is an uploaded price list whose changes a member is looking at
// before importing it. Confirming it turns it into a CatalogImport.
type ImportReview struct {
	ID                 int64     `json:"id"`
	WorkspaceID        int64     `json:"workspace_id"`
	PriceListID        int64     `json:"price_list_id"`
	UploadedByMemberID int64     `json:"uploaded_by_member_id"`
	Filename           string    `json:"filename"`
	StoragePath        string    `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`

	Workspace  *Workspace       `json:"workspace,omitzero" model:"belongs_to"`
	PriceList  *PriceList       `json:"price_list,omitzero" model:"belongs_to"`
	UploadedBy *WorkspaceMember `json:"uploaded_by,omitzero" model:"belongs_to"`
}
