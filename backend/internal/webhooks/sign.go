package webhooks

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// secretPrefix marks a Standard Webhooks signing secret.
const secretPrefix = "whsec_"

// secretBytes is the size of the random HMAC key of a new secret.
const secretBytes = 24

var (
	// ErrInvalidSecret: the secret is not "whsec_" + base64.
	ErrInvalidSecret = errors.New("webhooks: invalid secret")
	// ErrSignatureMismatch: no v1 signature in the header matches the body.
	ErrSignatureMismatch = errors.New("webhooks: signature mismatch")
	// ErrTimestampOutOfRange: the webhook-timestamp header is malformed or
	// outside the tolerance (replay protection).
	ErrTimestampOutOfRange = errors.New("webhooks: timestamp out of range")
)

// newSecret returns a fresh "whsec_<base64(24 random bytes)>" secret.
func newSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("webhooks: secret: %w", err)
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(b), nil
}

// secretKey decodes the HMAC key of a "whsec_…" secret.
func secretKey(secret string) ([]byte, error) {
	enc, ok := strings.CutPrefix(secret, secretPrefix)
	if !ok || enc == "" {
		return nil, ErrInvalidSecret
	}
	key, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(key) == 0 {
		return nil, ErrInvalidSecret
	}
	return key, nil
}

// signature computes the raw HMAC-SHA256 of "msgID.unix.payload".
func signature(key []byte, msgID string, unix int64, payload []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msgID))
	m.Write([]byte{'.'})
	m.Write([]byte(strconv.FormatInt(unix, 10)))
	m.Write([]byte{'.'})
	m.Write(payload)
	return m.Sum(nil)
}

// Sign returns the webhook-signature header value for one delivery:
// "v1," + base64(HMAC-SHA256(key, msgID + "." + unixSeconds(ts) + "." +
// payload)), where key is the base64-decoded part of the "whsec_" secret.
func Sign(secret string, msgID string, ts time.Time, payload []byte) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	return "v1," + base64.StdEncoding.EncodeToString(signature(key, msgID, ts.Unix(), payload)), nil
}

// Verify checks a received webhook the way a Standard Webhooks receiver
// does: tsHeader must be unix seconds within tolerance of now (tolerance <=
// 0 skips the check), and sigHeader (space-separated "v1,<base64>" entries;
// other versions are ignored) must contain a signature of
// msgID.tsHeader.payload under secret. The comparison is constant-time.
func Verify(secret, msgID, tsHeader, sigHeader string, payload []byte, tolerance time.Duration, now time.Time) error {
	key, err := secretKey(secret)
	if err != nil {
		return err
	}
	unix, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil {
		return ErrTimestampOutOfRange
	}
	if tolerance > 0 {
		d := now.Sub(time.Unix(unix, 0))
		if d > tolerance || d < -tolerance {
			return ErrTimestampOutOfRange
		}
	}
	want := signature(key, msgID, unix, payload)
	for _, entry := range strings.Fields(sigHeader) {
		version, sig, ok := strings.Cut(entry, ",")
		if !ok || version != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(sig)
		if err != nil {
			continue
		}
		if hmac.Equal(got, want) {
			return nil
		}
	}
	return ErrSignatureMismatch
}
