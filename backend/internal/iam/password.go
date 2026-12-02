package iam

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters (OWASP Password Storage Cheat Sheet minimum:
// m=19 MiB, t=2, p=1). Stored in the PHC string, so they can be raised
// later without invalidating existing hashes.
const (
	argonMemoryKiB = 19 * 1024
	argonTime      = 2
	argonThreads   = 1
	argonKeyLen    = 32
	argonSaltLen   = 16
)

// Password length bounds (core.yaml PasswordChangeRequest.newPassword).
const (
	MinPasswordLen = 12
	MaxPasswordLen = 128
)

// HashPassword returns the argon2id PHC string of pw:
// $argon2id$v=19$m=…,t=…,p=…$<salt>$<hash> (raw std base64).
func HashPassword(pw string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("iam: salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

var errBadHash = errors.New("iam: malformed password hash")

// VerifyPassword reports whether pw matches the PHC string encoded. The
// comparison is constant-time.
func VerifyPassword(pw, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errBadHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errBadHash
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 {
		return false, errBadHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errBadHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errBadHash
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHash is verified against when the login identifier is unknown, so
// response time does not reveal whether an account exists.
var dummyHash = func() string {
	h, err := HashPassword("dummy-password-for-timing")
	if err != nil {
		panic(err)
	}
	return h
}()

// tempAlphabet avoids look-alike characters (0/O, 1/l/I).
const tempAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"

// tempPasswordLen gives ~94 bits of entropy.
const tempPasswordLen = 16

// GenerateTemporaryPassword returns a random password that satisfies
// CheckPasswordStrength.
func GenerateTemporaryPassword() (string, error) {
	for {
		var b strings.Builder
		max := big.NewInt(int64(len(tempAlphabet)))
		for range tempPasswordLen {
			n, err := rand.Int(rand.Reader, max)
			if err != nil {
				return "", fmt.Errorf("iam: temporary password: %w", err)
			}
			b.WriteByte(tempAlphabet[n.Int64()])
		}
		pw := b.String()
		if CheckPasswordStrength(pw, "") == nil {
			return pw, nil
		}
	}
}

// commonPasswords is a short deny list of passwords that pass the length
// rule but are trivially guessed.
var commonPasswords = map[string]bool{
	"password1234": true, "password12345": true, "123456789012": true, "qwertyuiop12": true,
	"administrator": true, "admin1234567": true, "tekmapayamak": true, "iloveyou1234": true,
	"1q2w3e4r5t6y": true, "qwerty123456": true, "passw0rd1234": true, "welcome12345": true,
}

// CheckPasswordStrength returns ErrWeakPassword unless pw has
// MinPasswordLen..MaxPasswordLen characters, at least two character
// classes (letters, digits, other), at least six distinct characters, is
// not a well-known password and does not contain the local part of email
// (when it has 4+ characters).
func CheckPasswordStrength(pw, email string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen || n > MaxPasswordLen {
		return fmt.Errorf("%w: length must be %d to %d characters", ErrWeakPassword, MinPasswordLen, MaxPasswordLen)
	}
	var letters, digits, others bool
	distinct := map[rune]bool{}
	for _, r := range pw {
		distinct[r] = true
		switch {
		case unicode.IsLetter(r):
			letters = true
		case unicode.IsDigit(r):
			digits = true
		default:
			others = true
		}
	}
	classes := 0
	for _, c := range []bool{letters, digits, others} {
		if c {
			classes++
		}
	}
	if classes < 2 {
		return fmt.Errorf("%w: use at least two of letters, digits and symbols", ErrWeakPassword)
	}
	if len(distinct) < 6 {
		return fmt.Errorf("%w: too few distinct characters", ErrWeakPassword)
	}
	lower := strings.ToLower(pw)
	if commonPasswords[lower] {
		return fmt.Errorf("%w: too common", ErrWeakPassword)
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 4 && strings.Contains(lower, local) {
		return fmt.Errorf("%w: must not contain the email name", ErrWeakPassword)
	}
	return nil
}
