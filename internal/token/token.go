// Package token creates and hashes "sk_" bearer tokens.
package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// New returns a random token with 43 base62 characters (~256 bits).
func New() string {
	out := make([]byte, 0, 46)
	out = append(out, "sk_"...)
	buf := make([]byte, 1)
	for len(out) < 46 {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		if int(buf[0]) < 248 { // 248 = 4*62, avoids modulo bias
			out = append(out, alphabet[int(buf[0])%62])
		}
	}
	return string(out)
}

// Hash returns the hex SHA-256 of the token, the only form stored.
func Hash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// Bearer extracts the token from an Authorization header value.
func Bearer(h string) (string, bool) {
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	tok = strings.TrimSpace(tok)
	return tok, tok != ""
}
