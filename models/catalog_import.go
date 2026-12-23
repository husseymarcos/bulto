package models

import (
	"time"

	"go.laravel.com/db"

	"app/internal/spreadsheet"
)

type ImportStatus string

const (
	ImportQueued    ImportStatus = "queued"
	ImportRunning   ImportStatus = "running"
	ImportCompleted ImportStatus = "completed"
	ImportFailed    ImportStatus = "failed"
)

// CatalogImport tracks one uploaded price-list file and its outcome. Row
// errors are stored as reported, so valid rows stay imported while rejected
// rows remain visible instead of failing the whole file.
type CatalogImport struct {
	ID                 int64                           `json:"id"`
	WorkspaceID        int64                           `json:"workspace_id"`
	PriceListID        int64                           `json:"price_list_id"`
	ImportedByMemberID int64                           `json:"imported_by_member_id"`
	Filename           string                          `json:"filename"`
	StoragePath        string                          `json:"-"`
	HideProductIDs     *db.JSON[[]int64]               `json:"-" db:"hide_product_ids_json"`
	Status             ImportStatus                    `json:"status"`
	TotalRows          int64                           `json:"total_rows"`
	ImportedRows       int64                           `json:"imported_rows"`
	FailedRows         int64                           `json:"failed_rows"`
	Errors             db.JSON[[]spreadsheet.RowError] `json:"errors" db:"errors_json"`
	CreatedAt          time.Time                       `json:"created_at"`
	UpdatedAt          time.Time                       `json:"updated_at"`

	Workspace  *Workspace       `json:"workspace,omitzero" model:"belongs_to"`
	PriceList  *PriceList       `json:"price_list,omitzero" model:"belongs_to"`
	ImportedBy *WorkspaceMember `json:"imported_by,omitzero" model:"belongs_to"`
}
