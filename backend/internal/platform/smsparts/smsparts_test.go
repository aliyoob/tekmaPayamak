package smsparts

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestCount(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		enc   Encoding
		units int
		parts int
	}{
		{"empty", "", GSM7, 0, 0},
		{"short latin", "Hello", GSM7, 5, 1},
		{"160 latin", strings.Repeat("a", 160), GSM7, 160, 1},
		{"161 latin", strings.Repeat("a", 161), GSM7, 161, 2},
		{"306 latin", strings.Repeat("a", 306), GSM7, 306, 2},
		{"307 latin", strings.Repeat("a", 307), GSM7, 307, 3},
		{"ext chars cost 2", "{}", GSM7, 4, 1},
		{"80 braces = 160 septets", strings.Repeat("{", 80), GSM7, 160, 1},
		{"81 braces = 162 septets", strings.Repeat("{", 81), GSM7, 162, 2},
		{"euro is ext", "€", GSM7, 2, 1},
		{"newline and CR are basic", "a\r\nb", GSM7, 4, 1},
		{"persian 70", strings.Repeat("س", 70), UCS2, 70, 1},
		{"persian 71", strings.Repeat("س", 71), UCS2, 71, 2},
		{"persian 134", strings.Repeat("س", 134), UCS2, 134, 2},
		{"persian 135", strings.Repeat("س", 135), UCS2, 135, 3},
		{"persian 670 = 10 parts", strings.Repeat("س", 670), UCS2, 670, 10},
		{"persian 671 = 11 parts", strings.Repeat("س", 671), UCS2, 671, 11},
		{"latin 1530 = 10 parts", strings.Repeat("a", 1530), GSM7, 1530, 10},
		{"mixed forces ucs2", "code: 1234 کد", UCS2, 13, 1},
		{"ZWNJ forces ucs2", "می\u200cخواهم", UCS2, 8, 1},
		{"persian digits force ucs2", "۱۲۳۴", UCS2, 4, 1},
		{"emoji is 2 units", "😀", UCS2, 2, 1},
		{"35 emoji fit one part", strings.Repeat("😀", 35), UCS2, 70, 1},
		{"36 emoji need two", strings.Repeat("😀", 36), UCS2, 72, 2},
		{"lowercase ç is not gsm", "ç", UCS2, 1, 1},
		{"huge", strings.Repeat("س", 70000), UCS2, 70000, 1045},
	}
	for _, c := range cases {
		got := Count(c.body)
		if got.Encoding != c.enc || got.Units != c.units || got.Parts != c.parts {
			t.Errorf("%s: Count = %+v, want enc=%v units=%d parts=%d", c.name, got, c.enc, c.units, c.parts)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		parts   int
		wantErr error
	}{
		{"empty", "", 0, ErrEmpty},
		{"one part", "سلام", 1, nil},
		{"max persian", strings.Repeat("س", UCS2Multi*MaxParts), MaxParts, nil},
		{"over max persian", strings.Repeat("س", UCS2Multi*MaxParts+1), MaxParts + 1, ErrTooLong},
		{"max latin", strings.Repeat("a", GSM7Multi*MaxParts), MaxParts, nil},
		{"over max latin", strings.Repeat("a", GSM7Multi*MaxParts+1), MaxParts + 1, ErrTooLong},
		{"ext chars count double", strings.Repeat("{", GSM7Multi*MaxParts/2+1), MaxParts + 1, ErrTooLong},
		{"beyond protocol cap", strings.Repeat("س", UCS2Multi*MaxPartsCap+1), MaxPartsCap + 1, ErrTooLong},
	}
	for _, c := range cases {
		info, err := Validate(c.body)
		if !errors.Is(err, c.wantErr) || (c.wantErr == nil && err != nil) {
			t.Errorf("%s: Validate err = %v, want %v", c.name, err, c.wantErr)
		}
		if info.Parts != c.parts {
			t.Errorf("%s: Validate parts = %d, want %d", c.name, info.Parts, c.parts)
		}
	}
	if MaxParts > MaxPartsCap {
		t.Fatal("MaxParts must not exceed the protocol cap")
	}
}

func TestEscapeNotSplit(t *testing.T) {
	// 152 'a' then '{' (2 septets) must move '{' to part 2 since 154 > 153.
	body := strings.Repeat("a", 152) + "{" + strings.Repeat("a", 10)
	enc, parts := Split(body)
	if enc != GSM7 || len(parts) != 2 || parts[0] != strings.Repeat("a", 152) {
		t.Fatalf("got enc=%v parts=%d first=%d", enc, len(parts), len(parts[0]))
	}
}

func TestSurrogateNotSplit(t *testing.T) {
	body := strings.Repeat("س", 66) + "😀" + strings.Repeat("س", 10)
	_, parts := Split(body)
	if len(parts) != 2 || []rune(parts[1])[0] != '😀' {
		t.Fatalf("emoji split incorrectly: %d parts", len(parts))
	}
	if strings.Join(parts, "") != body {
		t.Fatal("split lost content")
	}
}

// TestSplitMatchesCount checks on random bodies that Split and Count agree,
// that parts concatenate back to the body and that no part exceeds the
// per-part budget.
func TestSplitMatchesCount(t *testing.T) {
	alphabet := []rune("aZ0 .{}[]€^|~\\\nسلام۱۲کگچپ😀👍🏽ç\u200c")
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 3000; i++ {
		n := rng.IntN(800)
		var b strings.Builder
		gsmOnly := rng.IntN(2) == 0
		for j := 0; j < n; j++ {
			r := alphabet[rng.IntN(len(alphabet))]
			if gsmOnly && septets(r) == 0 {
				r = 'x'
			}
			b.WriteRune(r)
		}
		body := b.String()
		info := Count(body)
		enc, parts := Split(body)
		if enc != info.Encoding || len(parts) != info.Parts {
			t.Fatalf("body %q: Count %+v, Split enc=%v parts=%d", body, info, enc, len(parts))
		}
		if strings.Join(parts, "") != body {
			t.Fatalf("body %q: parts do not concatenate back", body)
		}
		single, multi, cost := limits(enc)
		budget := multi
		if len(parts) == 1 {
			budget = single
		}
		total := 0
		for _, p := range parts {
			u := 0
			for _, r := range p {
				u += cost(r)
			}
			if u > budget || (len(parts) > 1 && u == 0) {
				t.Fatalf("body %q: part %q has %d units, budget %d", body, p, u, budget)
			}
			total += u
		}
		if total != info.Units {
			t.Fatalf("body %q: units %d vs %d", body, total, info.Units)
		}
	}
}

func TestEncodingString(t *testing.T) {
	if GSM7.String() != "gsm7" || UCS2.String() != "ucs2" {
		t.Fatal("Encoding.String")
	}
}

func BenchmarkCountLong(b *testing.B) {
	body := strings.Repeat("سلام دنیا ", 70)
	b.ReportAllocs()
	for b.Loop() {
		Count(body)
	}
}
