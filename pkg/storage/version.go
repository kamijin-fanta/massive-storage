package storage

import (
	"crypto/rand"
	"encoding/base64"
)

// GenerateVersionID generates a unique, unpredictable version ID
// It uses 128-bit (16 bytes) of cryptographically secure random data
// encoded as URL-safe base64 string
func GenerateVersionID() (string, error) {
	// Generate 128-bit random ID
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	// Base64 encode (URL-safe)
	versionID := base64.URLEncoding.EncodeToString(b)
	return versionID, nil
}
