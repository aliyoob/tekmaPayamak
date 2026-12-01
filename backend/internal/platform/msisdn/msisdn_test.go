package msisdn

import (
	"errors"
	"testing"
)

func TestNormalize(t *testing.T) {
	ok := []struct{ name, in, want string }{
		{"national", "09121234567", "989121234567"},
		{"bare nsn", "9121234567", "989121234567"},
		{"canonical", "989121234567", "989121234567"},
		{"plus", "+989121234567", "989121234567"},
		{"double zero", "00989121234567", "989121234567"},
		{"spaces", "0912 123 4567", "989121234567"},
		{"dashes", "0912-123-4567", "989121234567"},
		{"parens dots", "(0912) 123.4567", "989121234567"},
		{"persian digits", "۰۹۱۲۱۲۳۴۵۶۷", "989121234567"},
		{"arabic-indic digits", "٠٩١٢١٢٣٤٥٦٧", "989121234567"},
		{"persian digits with dashes", "۰۹۱۲-۱۲۳-۴۵۶۷", "989121234567"},
		{"leading LRM", "\u200e09351234567", "989351234567"},
		{"RLM inside", "0935\u200f1234567", "989351234567"},
		{"ZWNJ inside", "0935\u200c123\u200c4567", "989351234567"},
		// Copy/paste from Android/WhatsApp in an RTL UI wraps numbers in
		// LRE…PDF or LRI…PDI.
		{"LRE PDF wrapper", "\u202a+98 912 123 4567\u202c", "989121234567"},
		{"LRI PDI wrapper", "\u2066+98 912 123 4567\u2069", "989121234567"},
		{"RLE PDF wrapper", "\u202b0912 123 4567\u202c", "989121234567"},
		{"FSI PDI wrapper", "\u2068۰۹۱۲۱۲۳۴۵۶۷\u2069", "989121234567"},
		{"ALM", "\u061c09121234567", "989121234567"},
		// Excel "CSV UTF-8" puts a BOM before the first cell.
		{"BOM", "\ufeff09121234567", "989121234567"},
		{"NBSP", "0912\u00a0123\u00a04567", "989121234567"},
		{"narrow NBSP", "0912\u202f1234567", "989121234567"},
		{"tab", "0912\t1234567", "989121234567"},
		{"CRLF leftover", "09121234567\r", "989121234567"},
		{"trailing newline", "09121234567\n", "989121234567"},
		{"leading space before plus", " +989121234567", "989121234567"},
		{"LRM before plus", "\u200e+989121234567", "989121234567"},
		{"trailing space", "989121234567 ", "989121234567"},
		{"en dash", "0912–123–4567", "989121234567"},
		{"soft hyphen", "0912\u00ad1234567", "989121234567"},
		{"zero width space", "0912\u200b1234567", "989121234567"},
		// "+98 with trunk 0" forms.
		{"plus98 paren trunk", "+98 (0) 912 123 4567", "989121234567"},
		{"plus98 dash trunk", "+98-0912-123-4567", "989121234567"},
		{"plus98 space trunk", "+98 0912 123 4567", "989121234567"},
		{"0098 paren trunk", "0098 (0) 912 123 4567", "989121234567"},
		{"98 trunk no plus", "9809121234567", "989121234567"},
		{"irancell", "0935 123 4567", "989351234567"},
		{"mvno", "09981234567", "989981234567"},
	}
	for _, c := range ok {
		got, err := Normalize(c.in)
		if err != nil || got != c.want {
			t.Errorf("%s: Normalize(%q) = %q, %v; want %q", c.name, c.in, got, err, c.want)
		}
	}

	bad := []struct {
		name, in string
		want     error
	}{
		{"empty", "", ErrInvalid},
		{"only separators", " \u200e- ", ErrInvalid},
		{"too short", "0912123456", ErrInvalid},
		{"too long", "091212345678", ErrInvalid},
		{"too many digits", "00980912123456789", ErrInvalid},
		{"tehran landline", "02112345678", ErrLandline},
		{"isfahan landline intl", "+98 31 3123 4567", ErrLandline},
		{"short 98 landline", "98212345678", ErrInvalid},
		{"98 + 0 + 9 digits", "980912123456", ErrInvalid},
		{"usa", "+1 555 123 4567", ErrForeign},
		{"maldives", "+960 7123456", ErrForeign},
		{"maldives compact", "+9607123456", ErrForeign},
		{"lebanon", "+961 3123456", ErrForeign},
		{"plus without 98 (+91)", "+9121234567", ErrForeign},
		{"00 maldives", "00960 7123456", ErrForeign},
		{"00 uae", "00971501234567", ErrForeign},
		{"plus trunk", "+0912 123 4567", ErrInvalid},
		{"letter", "0912a234567", ErrInvalid},
		{"plus alone", "+", ErrInvalid},
		{"plus in middle", "9+121234567", ErrInvalid},
		{"plus at end", "09121234567+", ErrInvalid},
		{"double plus", "++989121234567", ErrInvalid},
		{"plus after digits", "98+9121234567", ErrInvalid},
		{"slash", "0912/1234567", ErrInvalid},
		{"comma list", "09121234567,09351234567", ErrInvalid},
		{"000", "000989121234567", ErrInvalid},
		{"fullwidth digits", "０９１２１２３４５６７", ErrInvalid},
	}
	for _, c := range bad {
		got, err := Normalize(c.in)
		if err == nil {
			t.Errorf("%s: Normalize(%q) = %q, want error", c.name, c.in, got)
			continue
		}
		if !errors.Is(err, c.want) || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: Normalize(%q) error = %v, want %v (wrapping ErrInvalid)", c.name, c.in, err, c.want)
		}
	}
}

func TestNormalizeDestination(t *testing.T) {
	ok := []struct {
		name, in, want string
		kind           DestinationKind
	}{
		{"mobile", "09121234567", "989121234567", DestMobile},
		{"mobile bare nsn", "9121234567", "989121234567", DestMobile},
		{"mobile intl", "+98 912 123 4567", "989121234567", DestMobile},
		{"isfahan national", "03131234567", "983131234567", DestLandline},
		{"tehran national", "02112345678", "982112345678", DestLandline},
		{"tehran spaced", "021 1234 5678", "982112345678", DestLandline},
		{"tehran dashed", "021-12345678", "982112345678", DestLandline},
		{"tehran intl", "+98 21 1234 5678", "982112345678", DestLandline},
		{"tehran intl trunk", "+98 (0)21 1234 5678", "982112345678", DestLandline},
		{"tehran 0098", "00982112345678", "982112345678", DestLandline},
		{"tehran canonical", "982112345678", "982112345678", DestLandline},
		{"mashhad persian digits", "۰۵۱۳۸۱۲۳۴۵۶", "985138123456", DestLandline},
		{"karaj", "026 3412 3456", "982634123456", DestLandline},
		{"sari", "011-33123456", "981133123456", DestLandline},
		{"sanandaj", "\u202a087 3312 3456\u202c", "988733123456", DestLandline},
	}
	for _, c := range ok {
		got, kind, err := NormalizeDestination(c.in)
		if err != nil || got != c.want || kind != c.kind {
			t.Errorf("%s: NormalizeDestination(%q) = %q, %v, %v; want %q, %v", c.name, c.in, got, kind, err, c.want, c.kind)
		}
	}

	bad := []struct {
		name, in string
		want     error
	}{
		{"bare landline nsn", "2112345678", ErrInvalid},
		{"local number without area code", "22334455", ErrInvalid},
		{"unknown area code 02", "02012345678", ErrInvalid},
		{"unknown area code 39", "03912345678", ErrInvalid},
		{"landline 7-digit subscriber", "0211234567", ErrInvalid},
		{"landline 9-digit subscriber", "021123456789", ErrInvalid},
		{"trunk 00 area", "00112345678", ErrInvalid},
		{"foreign", "+44 20 7946 0958", ErrForeign},
		{"empty", "", ErrInvalid},
	}
	for _, c := range bad {
		got, kind, err := NormalizeDestination(c.in)
		if !errors.Is(err, c.want) || kind != DestUnknown || got != "" {
			t.Errorf("%s: NormalizeDestination(%q) = %q, %v, %v; want error %v", c.name, c.in, got, kind, err, c.want)
		}
	}
}

func TestKindOfAndNational(t *testing.T) {
	cases := []struct {
		in       string
		kind     DestinationKind
		national string
	}{
		{"989121234567", DestMobile, "09121234567"},
		{"983131234567", DestLandline, "03131234567"},
		{"982112345678", DestLandline, "02112345678"},
		{"980212345678", DestUnknown, "980212345678"}, // area 02 does not exist
		{"09121234567", DestUnknown, "09121234567"},
		{"+989121234567", DestUnknown, "+989121234567"},
		{"98912123456a", DestUnknown, "98912123456a"},
		{"", DestUnknown, ""},
	}
	for _, c := range cases {
		if got := KindOf(c.in); got != c.kind {
			t.Errorf("KindOf(%q) = %v, want %v", c.in, got, c.kind)
		}
		if got := National(c.in); got != c.national {
			t.Errorf("National(%q) = %q, want %q", c.in, got, c.national)
		}
	}
	if !IsCanonical("989121234567") || IsCanonical("983131234567") || IsCanonical("09121234567") {
		t.Error("IsCanonical must accept only canonical mobiles")
	}
	for k, s := range map[DestinationKind]string{DestUnknown: "unknown", DestMobile: "mobile", DestLandline: "landline"} {
		if k.String() != s {
			t.Errorf("%d.String() = %q, want %q", k, k.String(), s)
		}
	}
}

// TestCanonicalIsFixedPoint checks that canonical output normalizes to itself.
func TestCanonicalIsFixedPoint(t *testing.T) {
	for _, in := range []string{"09121234567", "+98 31 3123 4567", "021-1234-5678", "00989351234567"} {
		c, k, err := NormalizeDestination(in)
		if err != nil {
			t.Fatalf("NormalizeDestination(%q): %v", in, err)
		}
		c2, k2, err := NormalizeDestination(c)
		if err != nil || c2 != c || k2 != k || KindOf(c) != k {
			t.Errorf("canonical %q not a fixed point: %q %v %v", c, c2, k2, err)
		}
		n2, k3, err := NormalizeDestination(National(c))
		if err != nil || n2 != c || k3 != k {
			t.Errorf("National(%q) does not round trip: %q %v %v", c, n2, k3, err)
		}
	}
}

func TestOperatorOf(t *testing.T) {
	cases := map[string]Operator{
		"989121234567": OperatorMCI,
		"989901234567": OperatorMCI,
		"989351234567": OperatorIrancell,
		"989011234567": OperatorIrancell,
		"989211234567": OperatorRightel,
		"989981234567": OperatorMVNO,
		"989501234567": OperatorUnknown,
		"983131234567": OperatorUnknown, // landline
		"not-a-number": OperatorUnknown,
	}
	for in, want := range cases {
		if got := OperatorOf(in); got != want {
			t.Errorf("OperatorOf(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestOperatorString(t *testing.T) {
	for _, op := range []Operator{OperatorUnknown, OperatorMCI, OperatorIrancell, OperatorRightel, OperatorMVNO} {
		if got := ParseOperator(op.String()); got != op {
			t.Errorf("ParseOperator(%q) = %v, want %v", op.String(), got, op)
		}
	}
	if ParseOperator("MCI") != OperatorMCI {
		t.Error("ParseOperator must be case-insensitive")
	}
}

func TestMustNormalizePanics(t *testing.T) {
	if MustNormalize("09121234567") != "989121234567" {
		t.Fatal("MustNormalize")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustNormalize must panic on invalid input")
		}
	}()
	MustNormalize("021")
}

func FuzzNormalizeDestination(f *testing.F) {
	for _, s := range []string{"09121234567", "+98 (0) 21 1234 5678", "\ufeff۰۹۱۲۱۲۳۴۵۶۷", "+960 7123456", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		c, k, err := NormalizeDestination(in)
		if err != nil {
			if !errors.Is(err, ErrInvalid) || k != DestUnknown || c != "" {
				t.Fatalf("bad error result %q %v %v", c, k, err)
			}
			return
		}
		if KindOf(c) != k || k == DestUnknown {
			t.Fatalf("NormalizeDestination(%q) = %q kind %v, KindOf = %v", in, c, k, KindOf(c))
		}
		m, merr := Normalize(in)
		switch k {
		case DestMobile:
			if merr != nil || m != c {
				t.Fatalf("Normalize(%q) = %q %v, want %q", in, m, merr, c)
			}
		case DestLandline:
			if !errors.Is(merr, ErrLandline) {
				t.Fatalf("Normalize(%q) = %v, want ErrLandline", in, merr)
			}
		}
	})
}
