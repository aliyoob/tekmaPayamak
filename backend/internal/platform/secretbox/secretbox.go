// Package secretbox encrypts secrets at rest (provider tokens, SMPP
// passwords, TOTP seeds) with AES-256-GCM and supports key rotation.
//
// Ciphertext format: "<kid>:<base64url(nonce || ciphertext || tag)>".
// The kid identifies which key decrypts it, so old values stay readable after
// the active key changes. The optional associated data (aad) binds a
// ciphertext to its context (e.g. "provider_accounts:<id>") so a value copied
// into another row fails to decrypt.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrUnknownKey = errors.New("secretbox: unknown key id")
	ErrMalformed  = errors.New("secretbox: malformed ciphertext")
	ErrDecrypt    = errors.New("secretbox: decryption failed")
)

// Box holds the key ring.
type Box struct {
	keys   map[string]cipher.AEAD
	active string
}

// Parse builds a Box from "kid:base64key,kid:base64key" and the active kid.
// Keys must decode (std or url base64) to exactly 32 bytes.
func Parse(spec, active string) (*Box, error) {
	b := &Box{keys: map[string]cipher.AEAD{}, active: active}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kid, enc, ok := strings.Cut(part, ":")
		if !ok || kid == "" || strings.ContainsAny(kid, ": ") {
			return nil, fmt.Errorf("secretbox: bad key entry %q", redact(part))
		}
		key, err := decodeKey(enc)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", kid, err)
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", kid, err)
		}
		if _, dup := b.keys[kid]; dup {
			return nil, fmt.Errorf("secretbox: duplicate key id %q", kid)
		}
		b.keys[kid] = aead
	}
	if _, ok := b.keys[active]; !ok {
		return nil, fmt.Errorf("secretbox: active key %q not in key ring", active)
	}
	return b, nil
}

// Encrypt seals plaintext with the active key.
func (b *Box) Encrypt(plaintext, aad []byte) (string, error) {
	aead := b.keys[b.active]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secretbox: nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, plaintext, aad)
	return b.active + ":" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// EncryptString is Encrypt for strings.
func (b *Box) EncryptString(plaintext, aad string) (string, error) {
	return b.Encrypt([]byte(plaintext), []byte(aad))
}

// Decrypt opens a value produced by Encrypt.
func (b *Box) Decrypt(ciphertext string, aad []byte) ([]byte, error) {
	kid, enc, ok := strings.Cut(ciphertext, ":")
	if !ok {
		return nil, ErrMalformed
	}
	aead, ok := b.keys[kid]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKey, kid)
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(raw) < aead.NonceSize()+aead.Overhead() {
		return nil, ErrMalformed
	}
	nonce, sealed := raw[:aead.NonceSize()], raw[aead.NonceSize():]
	pt, err := aead.Open(nil, nonce, sealed, aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// DecryptString is Decrypt for strings.
func (b *Box) DecryptString(ciphertext, aad string) (string, error) {
	pt, err := b.Decrypt(ciphertext, []byte(aad))
	return string(pt), err
}

// NeedsRotation reports whether ciphertext was sealed with a non-active key.
func (b *Box) NeedsRotation(ciphertext string) bool {
	kid, _, _ := strings.Cut(ciphertext, ":")
	return kid != b.active
}

// GenerateKey returns a new random 32-byte key, base64-encoded (std).
func GenerateKey() (string, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(k), nil
}

func decodeKey(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if k, err := enc.DecodeString(s); err == nil {
			if len(k) != 32 {
				return nil, fmt.Errorf("key must be 32 bytes, got %d", len(k))
			}
			return k, nil
		}
	}
	return nil, errors.New("key is not valid base64")
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

func redact(s string) string {
	kid, _, _ := strings.Cut(s, ":")
	return kid + ":<redacted>"
}
