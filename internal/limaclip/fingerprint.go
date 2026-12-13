package limaclip

import (
	"crypto/sha256"
	"encoding/hex"
)

// MaxTextBytes is the largest clipboard text this app will serve or apply.
// The limit is measured in bytes of UTF-8 text, not runes.
const MaxTextBytes = 1 << 20 // 1 MiB

// WithinSizeLimit reports whether text may be synced.
func WithinSizeLimit(text string) bool {
	return len(text) <= MaxTextBytes
}

// Fingerprint returns a stable hex SHA-256 of the text. It is used only to
// notice that the remote clipboard is unchanged; the text itself is never
// logged.
func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
