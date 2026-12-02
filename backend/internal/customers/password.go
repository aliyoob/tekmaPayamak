package customers

import (
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"tekmapayamak/internal/iam"
)

// Password length bounds (Password in the portal spec).
const (
	MinPasswordLen = 8
	MaxPasswordLen = 128
)

// commonPasswords is a short deny list of passwords that pass the length
// and class rules but are guessed first.
var commonPasswords = map[string]bool{
	"password1": true, "password12": true, "password123": true, "passw0rd": true, "p@ssw0rd": true,
	"12345678a": true, "a12345678": true, "123456789a": true, "abc12345": true, "abcd1234": true,
	"qwerty123": true, "qwerty12": true, "1qaz2wsx": true, "1q2w3e4r": true, "1q2w3e4r5t": true,
	"iloveyou1": true, "welcome1": true, "admin123": true, "admin1234": true, "tekma123": true,
	"tekmapayamak1": true, "payamak123": true, "asdf1234": true, "zaq12wsx": true,
}

// CheckPasswordStrength returns ErrWeakPassword unless pw has
// MinPasswordLen..MaxPasswordLen characters, at least two character
// classes (letters, digits, other), at least five distinct characters, is
// not a well-known password and does not contain the user's mobile number
// (mobile: canonical 989…, "" to skip). The rules mirror the admin policy
// (iam.CheckPasswordStrength) with the portal's shorter minimum.
func CheckPasswordStrength(pw, mobile string) error {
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
	if len(distinct) < 5 {
		return fmt.Errorf("%w: too few distinct characters", ErrWeakPassword)
	}
	lower := strings.ToLower(pw)
	if commonPasswords[lower] {
		return fmt.Errorf("%w: too common", ErrWeakPassword)
	}
	// 989121234567 → "9121234567" (also catches 09121234567).
	if len(mobile) == 12 && strings.Contains(lower, mobile[2:]) {
		return fmt.Errorf("%w: must not contain the mobile number", ErrWeakPassword)
	}
	return nil
}

// hashPassword returns the argon2id PHC string of pw (iam's parameters).
func hashPassword(pw string) (string, error) { return iam.HashPassword(pw) }

// verifyPassword reports whether pw matches the PHC string encoded.
func verifyPassword(pw, encoded string) (bool, error) { return iam.VerifyPassword(pw, encoded) }

var (
	dummyOnce sync.Once
	dummy     string
)

// dummyHash is verified against for an unknown mobile, so the response
// time does not reveal whether a user exists. Computed on first use.
func dummyHash() string {
	dummyOnce.Do(func() {
		h, err := hashPassword("dummy-password-for-timing")
		if err != nil {
			panic(err)
		}
		dummy = h
	})
	return dummy
}
