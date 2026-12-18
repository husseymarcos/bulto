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
