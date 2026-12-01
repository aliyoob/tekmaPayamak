package iam

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse 1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash %q", h)
	}
	if ok, err := VerifyPassword("correct horse 1", h); !ok || err != nil {
		t.Fatalf("verify: %v %v", ok, err)
	}
	if ok, _ := VerifyPassword("correct horse 2", h); ok {
		t.Fatal("wrong password verified")
	}
	if _, err := VerifyPassword("x", "$bcrypt$"); err == nil {
		t.Fatal("malformed hash accepted")
	}
}

func TestPasswordStrength(t *testing.T) {
	for pw, ok := range map[string]bool{
		"short1!":                 false,
		"aaaaaaaaaaaaaaaa":        false, // one class
		"abababab1212":            false, // few distinct
		"password1234":            false, // common
		"N3w-secure-pass":         true,
		"ali.reza.2024!":          true,
		"alireza-was-here-99":     false, // contains email name
		strings.Repeat("ab1", 50): false, // too long
	} {
		err := CheckPasswordStrength(pw, "alireza@example.com")
		if (err == nil) != ok {
			t.Errorf("%q: err=%v, want ok=%v", pw, err, ok)
		}
		if err != nil && !errors.Is(err, ErrWeakPassword) {
			t.Errorf("%q: %v is not ErrWeakPassword", pw, err)
		}
	}
	for range 20 {
		pw, err := GenerateTemporaryPassword()
		if err != nil || CheckPasswordStrength(pw, "") != nil || len(pw) != tempPasswordLen {
			t.Fatalf("temporary password %q: %v", pw, err)
		}
	}
}

func TestTOTPRFC6238(t *testing.T) {
	// RFC 6238 appendix B, SHA1 seed "12345678901234567890"; the 6-digit
	// code is the last 6 digits of the 8-digit vector.
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		got, err := TOTPCode(secret, TOTPStep(time.Unix(ts, 0)))
		if err != nil || got != want {
			t.Errorf("t=%d: %s, want %s (%v)", ts, got, want, err)
		}
	}
	now := time.Unix(1234567890, 0)
	code, _ := TOTPCode(secret, TOTPStep(now))
	step, ok := verifyTOTP(secret, code, now, 0)
	if !ok || step != TOTPStep(now) {
		t.Fatal("current code rejected")
	}
	if _, ok := verifyTOTP(secret, code, now, step); ok {
		t.Fatal("replay accepted")
	}
	if _, ok := verifyTOTP(secret, code, now.Add(90*time.Second), 0); ok {
		t.Fatal("code three steps old accepted")
	}
	prev, _ := TOTPCode(secret, TOTPStep(now)-1)
	if _, ok := verifyTOTP(secret, prev, now, 0); !ok {
		t.Fatal("one step of skew rejected")
	}
	if u := TOTPURL("tekmaPayamak", "a@b.c", secret); !strings.HasPrefix(u, "otpauth://totp/tekmaPayamak:a@b.c?") {
		t.Fatalf("url %s", u)
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(2, time.Minute)
	now := time.Unix(0, 0)
	l.fail("k", now)
	if _, b := l.blocked("k", now); b {
		t.Fatal("blocked after 1")
	}
	l.fail("k", now)
	if d, b := l.blocked("k", now.Add(10*time.Second)); !b || d != 50*time.Second {
		t.Fatalf("blocked=%v d=%v", b, d)
	}
	if _, b := l.blocked("k", now.Add(time.Minute)); b {
		t.Fatal("still blocked after window")
	}
	l.fail("k", now)
	l.reset("k")
	if _, b := l.blocked("k", now); b {
		t.Fatal("blocked after reset")
	}
}
