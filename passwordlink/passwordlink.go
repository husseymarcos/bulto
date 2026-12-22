// Package passwordlink makes and reads the emailed links that replace a
// forgotten password.
//
// A link is a signed URL carrying a fingerprint of the current password
// hash, so it stops working once the password changes. The framework's own
// reset tokens live in the default cache, which production keeps in memory:
// every deploy would void the links already sent.
package passwordlink

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
)

const lifetime = time.Hour

// Expired is what people read when their link no longer works.
const Expired = "El enlace venció o ya se usó. Pedí uno nuevo."

func URL(ctx context.Context, user models.User) (string, error) {
	return urls.TemporarySignedRoute(ctx, "password.replace", lifetime,
		"user", user.ID, "fingerprint", fingerprint(user))
}

// User returns the account the signed link belongs to, or nil when the
// link expired, was altered, or was already used.
func User(r *web.Request) (*models.User, error) {
	if !r.HasValidSignature() {
		return nil, nil
	}
	id, err := r.PathInt("user")
	if err != nil {
		return nil, nil
	}
	user, err := model.Query[models.User]().WhereEq("id", id).First(r)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(fingerprint(user)), []byte(r.PathValue("fingerprint"))) != 1 {
		return nil, nil
	}
	return &user, nil
}

func fingerprint(user models.User) string {
	sum := sha256.Sum256([]byte(user.Password))
	return hex.EncodeToString(sum[:16])
}
