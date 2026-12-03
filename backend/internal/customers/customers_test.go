package customers

import (
	"errors"
	"slices"
	"testing"
	"time"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/notify"
)

func TestCheckPasswordStrength(t *testing.T) {
	tests := []struct {
		pw, mobile string
		ok         bool
	}{
		{"Strong-Pass-1404!", "989121234567", true},
		{"abc12345x", "", true},
		{"short1!", "", false},                  // 7 characters
		{"abcdefghij", "", false},               // one class
		{"1111111111a", "", false},              // too few distinct characters
		{"Password123", "", false},              // common (case-insensitive)
		{"x9121234567y", "989121234567", false}, // contains the mobile
		{"x09121234567", "989121234567", false},
		{string(make([]byte, 129)), "", false},
	}
	for _, tt := range tests {
		err := CheckPasswordStrength(tt.pw, tt.mobile)
		if (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrWeakPassword)) {
			t.Errorf("CheckPasswordStrength(%q) = %v, want ok=%v", tt.pw, err, tt.ok)
		}
	}
}

func TestRoles(t *testing.T) {
	for r, perms := range RolePermissions {
		if !r.Valid() {
			t.Errorf("%s invalid", r)
		}
		for _, p := range perms {
			if !p.Valid() {
				t.Errorf("%s grants unknown %s", r, p)
			}
		}
	}
	if RoleOwner.Invitable() || !RoleAdmin.Invitable() || Role("root").Invitable() {
		t.Fatal("Invitable")
	}
	if got := RolesWith(PermWalletPay); !slices.Equal(got, []Role{RoleOwner, RoleAdmin, RoleFinance}) {
		t.Fatalf("RolesWith(wallet.pay) = %v", got)
	}
	if got := RolesWith(PermSupportUse); len(got) != 6 {
		t.Fatalf("RolesWith(support.use) = %v", got)
	}
}

// Every notification audience is a permission some role holds, so every
// account-wide notification reaches somebody.
func TestNotificationAudiences(t *testing.T) {
	for _, k := range notify.Kinds() {
		p := Permission(notify.Audience(k))
		if !p.Valid() || len(RolesWith(p)) == 0 {
			t.Errorf("%s: audience %q is not a granted permission", k, p)
		}
	}
}

func TestVerifyTOTP(t *testing.T) {
	secret, err := iam.NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	step := iam.TOTPStep(now)
	code := func(s int64) string {
		c, err := iam.TOTPCode(secret, s)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if got, ok := verifyTOTP(secret, code(step), now, 0); !ok || got != step {
		t.Fatalf("current step: %d %v", got, ok)
	}
	if _, ok := verifyTOTP(secret, code(step+1), now, 0); !ok {
		t.Fatal("next step (skew) refused")
	}
	if _, ok := verifyTOTP(secret, code(step+2), now, 0); ok {
		t.Fatal("two steps ahead accepted")
	}
	if _, ok := verifyTOTP(secret, code(step), now, step); ok {
		t.Fatal("reused step accepted")
	}
	if _, ok := verifyTOTP(secret, "12345", now, 0); ok {
		t.Fatal("short code accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(2, time.Minute)
	now := time.Unix(0, 0)
	if _, blocked := l.blocked("k", now); blocked {
		t.Fatal("blocked before failures")
	}
	l.fail("k", now)
	l.fail("k", now.Add(time.Second))
	if d, blocked := l.blocked("k", now.Add(10*time.Second)); !blocked || d != 50*time.Second {
		t.Fatalf("blocked = %v %v", d, blocked)
	}
	if _, blocked := l.blocked("k", now.Add(time.Minute)); blocked {
		t.Fatal("still blocked after the window")
	}
	if l.failures("k", now.Add(2*time.Minute)) != 0 {
		t.Fatal("failures outlive the window")
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got, err := NormalizeEmail(" Ali@Example.COM "); err != nil || got != "Ali@example.com" {
		t.Fatalf("NormalizeEmail = %q %v", got, err)
	}
	for _, bad := range []string{"", "ali", "Ali <ali@example.com>", "a@"} {
		if _, err := NormalizeEmail(bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("NormalizeEmail(%q) = %v", bad, err)
		}
	}
}

func TestIdleExpiry(t *testing.T) {
	s := NewService(Deps{}, Config{})
	seen := time.Unix(1_800_000_000, 0)
	far := seen.Add(365 * 24 * time.Hour)
	if got := s.idleExpiry(false, seen, far); got != seen.Add(12*time.Hour) {
		t.Fatalf("idle = %v", got)
	}
	if got := s.idleExpiry(true, seen, far); got != seen.Add(7*24*time.Hour) {
		t.Fatalf("remember idle = %v", got)
	}
	if got := s.idleExpiry(true, seen, seen.Add(time.Hour)); got != seen.Add(time.Hour) {
		t.Fatalf("absolute cap = %v", got)
	}
}
