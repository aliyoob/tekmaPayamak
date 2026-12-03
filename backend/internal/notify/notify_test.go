package notify

import (
	"strings"
	"testing"
	"unicode"

	"tekmapayamak/internal/platform/money"
)

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != CodeLength || strings.IndexFunc(c, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 190 {
		t.Fatalf("only %d distinct codes of 200", len(seen))
	}
}

func TestCodeHashBindsChallengeAndPurpose(t *testing.T) {
	h := codeHash("c1", PurposeLogin, "12345")
	for _, other := range []string{codeHash("c2", PurposeLogin, "12345"), codeHash("c1", PurposeReset, "12345"),
		codeHash("c1", PurposeLogin, "12346")} {
		if other == h {
			t.Fatal("hash collision across challenge/purpose/code")
		}
	}
	if strings.Contains(h, "12345") {
		t.Fatal("hash contains the code")
	}
}

// The code is the first run of digits of the SMS (dev tools and autofill
// read it so).
func TestCodeText(t *testing.T) {
	for _, p := range []Purpose{PurposeSignup, PurposeLogin, PurposeReset, PurposeCommitment} {
		text := codeText(p, "04217")
		i := strings.IndexFunc(text, unicode.IsDigit)
		if i < 0 || !strings.HasPrefix(text[i:], "04217") {
			t.Errorf("%s: %q", p, text)
		}
	}
}

func TestKindsHaveAudienceAndGroups(t *testing.T) {
	for _, k := range Kinds() {
		if !k.Valid() || Audience(k) == "" {
			t.Errorf("%s: audience", k)
		}
	}
	if GroupOf(KindTopupRejected) != GroupLowBalance || GroupOf(KindInvitation) != "" || GroupOf(KindLoginNewDevice) != GroupLoginAlert {
		t.Fatal("GroupOf")
	}
	if Kind("nope").Valid() {
		t.Fatal("unknown kind valid")
	}
}

func TestCut(t *testing.T) {
	if got := cut("  سلام  ", 100); got != "سلام" {
		t.Fatalf("trim: %q", got)
	}
	got := cut("سلام", 5) // 8 bytes; 5 falls inside the third rune
	if got != "سل" {
		t.Fatalf("cut = %q", got)
	}
}

func TestFormatToman(t *testing.T) {
	tests := map[money.Rial]string{
		0:          "۰ تومان",
		1_234_560:  "۱۲۳٬۴۵۶ تومان",
		-5_000_000: "منفی ۵۰۰٬۰۰۰ تومان",
	}
	for in, want := range tests {
		if got := formatToman(in); got != want {
			t.Errorf("formatToman(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultPreferences(t *testing.T) {
	s := NewService(nil, nil, nil, nil, nil, Config{})
	p := s.DefaultPreferences()
	if !p.For(GroupKYC).SMS || p.For(GroupLoginAlert).SMS || p.For(GroupTemplates).SMS || !p.For(GroupTemplates).Email ||
		p.LowBalanceThreshold != 1_000_000 {
		t.Fatalf("defaults = %+v", p)
	}
	if len(p.Channels) != len(Groups()) {
		t.Fatal("a group has no default")
	}
}
