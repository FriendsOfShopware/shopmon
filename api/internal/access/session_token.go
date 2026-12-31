package access

import (
	"crypto/sha256"
	"encoding/hex"
)

// HashSessionToken returns the value stored in session.token for a bearer
// token. Only the SHA-256 hash is persisted, so a database read or backup
// does not contain usable sessions. Every query that writes or looks up a
// session by token must pass this hash, never the plaintext token.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
