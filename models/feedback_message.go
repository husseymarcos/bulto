package models

import "time"

type FeedbackCategory string

const (
	FeedbackImprovement FeedbackCategory = "improvement"
	FeedbackQuestion    FeedbackCategory = "question"
	FeedbackBug         FeedbackCategory = "bug"
)

func (c FeedbackCategory) Label() string {
	switch c {
	case FeedbackImprovement:
		return "Mejora"
	case FeedbackQuestion:
		return "Duda"
	case FeedbackBug:
		return "Problema"
	default:
		return string(c)
	}
}

type FeedbackMessage struct {
	ID          int64            `json:"id"`
	UserID      int64            `json:"user_id"`
	WorkspaceID *int64           `json:"workspace_id,omitempty"`
	Category    FeedbackCategory `json:"category"`
	Message     string           `json:"message"`
	PagePath    string           `json:"page_path"`
	MemberRole  string           `json:"member_role"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`

	User      *User      `json:"user,omitzero" model:"belongs_to"`
	Workspace *Workspace `json:"workspace,omitzero" model:"belongs_to"`
}
