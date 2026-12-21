// Package referral credits new accounts to the buyer catalog that brought
// them in. Catalog pages sign off with a link to /?ref=<workspace slug>.
package referral

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

const sessionKey = "referral"

// Remember keeps the visit's ref, if it carries one, until sign-up.
func Remember(r *web.Request) {
	if ref := r.URL.Query().Get("ref"); ref != "" && len(ref) <= 255 {
		r.Session().Put(sessionKey, ref)
	}
}

// Slug is the ref this visitor arrived with, or "".
func Slug(r *web.Request) string {
	slug, _ := r.Session().Value[string](sessionKey)
	return slug
}

// WorkspaceID resolves a remembered slug. A ref that matches no workspace
// credits nobody: it must never get in the way of a sign-up.
func WorkspaceID(ctx context.Context, slug string) (*int64, error) {
	if slug == "" {
		return nil, nil
	}
	workspace, err := model.Query[models.Workspace]().WhereEq("slug", slug).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &workspace.ID, nil
}
