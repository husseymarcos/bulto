// Package tokens mints the random hex tokens the public surfaces
// share: share-link tokens and buyer session tokens are both 32 random
// bytes hex-encoded (64 chars). One helper so the length and encoding
// cannot drift between them.
package tokens

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a fresh token: 32 random bytes as 64 hex characters.
func New() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
