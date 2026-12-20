// Package security holds helpers for storing credentials safely.
package security

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// hashPrefix marks a stored token as a SHA-256 digest. Tokens are long random
// values (64 random bytes), so a fast hash is enough: there is nothing to
// brute-force, and a deterministic hash keeps lookups indexed.
const hashPrefix = "sha256:"

// HashToken returns the value stored in the database for a bearer token.
// The plaintext token is only ever shown once, when it is created.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hashPrefix + hex.EncodeToString(sum[:])
}

// IsHashed reports whether a stored token value is already a digest.
func IsHashed(stored string) bool {
	return strings.HasPrefix(stored, hashPrefix)
}

// TokenMatches compares a presented token with a stored digest in constant time.
func TokenMatches(presented, stored string) bool {
	return subtle.ConstantTimeCompare([]byte(HashToken(presented)), []byte(stored)) == 1
}
