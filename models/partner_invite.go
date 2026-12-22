package models

import "time"

// PartnerInvite is one person's invitation to Liquida. CreatedAt is when
// they first saw it.
type PartnerInvite struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	OpenedAt    *time.Time `json:"opened_at"`
	DismissedAt *time.Time `json:"dismissed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}
