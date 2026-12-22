// Package referral credits new accounts to what brought them in: a buyer
// catalog, which signs off with a link to /?ref=<workspace slug>, or another
// app, which links to /?from=<app>&at=<spot in it>.
package referral

import (
	"context"
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

const (
	sessionKey   = "referral"
	sourceKey    = "signup_source"
	placementKey = "signup_placement"
)

var label = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// Remember keeps the visit's ref and origin, if it carries them, until sign-up.
func Remember(r *web.Request) {
	if ref := r.URL.Query().Get("ref"); ref != "" && len(ref) <= 255 {
		r.Session().Put(sessionKey, ref)
	}
	if from := r.URL.Query().Get("from"); label.MatchString(from) {
		r.Session().Put(sourceKey, from)
		r.Session().Forget(placementKey)
		if at := r.URL.Query().Get("at"); label.MatchString(at) {
			r.Session().Put(placementKey, at)
		}
	}
}

// Origin is the app this visitor came from and the spot in it that held the
// link. Each is nil when unknown.
func Origin(r *web.Request) (source, placement *string) {
	remembered := func(key string) *string {
		if value, ok := r.Session().Value[string](key); ok {
			return &value
		}
		return nil
	}
	return remembered(sourceKey), remembered(placementKey)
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
