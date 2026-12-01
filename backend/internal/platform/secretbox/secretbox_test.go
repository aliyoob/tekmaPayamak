package secretbox

import (
	"errors"
	"strings"
	"testing"
)

func mustKey(t *testing.T) string {
	t.Helper()
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundTripAndAAD(t *testing.T) {
	b, err := Parse("k1:"+mustKey(t), "k1")
	if err != nil {
		t.Fatal(err)
	}
	ct, err := b.EncryptString("pishgam-token", "provider_accounts:1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ct, "pishgam-token") || !strings.HasPrefix(ct, "k1:") {
		t.Fatalf("unexpected ciphertext %q", ct)
	}
	pt, err := b.DecryptString(ct, "provider_accounts:1")
	if err != nil || pt != "pishgam-token" {
		t.Fatalf("round trip failed: %q %v", pt, err)
	}
	if _, err := b.DecryptString(ct, "provider_accounts:2"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("expected ErrDecrypt for wrong aad, got %v", err)
	}
}

func TestRotation(t *testing.T) {
	k1, k2 := mustKey(t), mustKey(t)
	old, _ := Parse("k1:"+k1, "k1")
	ct, _ := old.EncryptString("s", "")
	b, err := Parse("k1:"+k1+",k2:"+k2, "k2")
	if err != nil {
		t.Fatal(err)
	}
	if !b.NeedsRotation(ct) {
		t.Fatal("expected rotation needed")
	}
	if pt, err := b.DecryptString(ct, ""); err != nil || pt != "s" {
		t.Fatalf("old key decrypt: %q %v", pt, err)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string][2]string{
		"missing active": {"k1:" + mustKey(t), "k2"},
		"short key":      {"k1:AAAA", "k1"},
		"no colon":       {"k1", "k1"},
	}
	for name, c := range cases {
		if _, err := Parse(c[0], c[1]); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := Parse("k1:"+mustKey(t), "k1"); err != nil {
		t.Fatal(err)
	}
}

func TestMalformed(t *testing.T) {
	b, _ := Parse("k1:"+mustKey(t), "k1")
	for _, ct := range []string{"", "k1", "k1:!!", "k1:AAAA", "zz:AAAA"} {
		if _, err := b.Decrypt(ct, nil); err == nil {
			t.Errorf("%q: expected error", ct)
		}
	}
}
