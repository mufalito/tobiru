package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// GenerateAPIKey creates a Stripe-style API key (e.g., sk_test_<48 hex chars>),
// its display prefix, and its SHA-256 hash for storage.
func GenerateAPIKey(network string) (rawKey, prefix, hash string, err error) {
	envTag := "test"
	if network == "mainnet" {
		envTag = "live"
	}
	b := make([]byte, 24)
	if _, err = rand.Read(b); err != nil {
		return "", "", "", err
	}
	rawKey = fmt.Sprintf("sk_%s_%s", envTag, hex.EncodeToString(b))
	prefix = rawKey[:14]
	hash = HashAPIKey(rawKey)
	return rawKey, prefix, hash, nil
}

// HashAPIKey returns the hex-encoded SHA-256 digest of an API key.
func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(rawKey))
	return hex.EncodeToString(sum[:])
}

// GenerateWebhookSecret creates a webhook signing secret prefixed with whsec_.
func GenerateWebhookSecret() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "whsec_" + hex.EncodeToString(b), nil
}
