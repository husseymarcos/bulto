package models

import (
	"time"

	"go.laravel.com/auth"
)

type Category struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspace_id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	SortOrder   int64     `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Workspace *Workspace `json:"workspace,omitzero" model:"belongs_to"`
	Products  []Product  `json:"products,omitzero" model:"has_many"`
}

func ViewCategory(category *Category) auth.Ability[User] {
	return memberOf(category.WorkspaceID)
}

func CreateCategory(workspace *Workspace) auth.Ability[User] {
	return adminOf(workspace.ID)
}

func UpdateCategory(category *Category) auth.Ability[User] {
	return adminOf(category.WorkspaceID)
}

func DeleteCategory(category *Category) auth.Ability[User] {
	return adminOf(category.WorkspaceID)
}
