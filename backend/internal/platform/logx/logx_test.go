package logx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestMaskMSISDN(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"short", "1234567", "*******"},
		{"short with plus", "+123456", "*******"},
		{"letters only", "abc", "***"},
		{"8 digits landline local", "22334455", "22****55"},
		{"9 digits", "021223344", "021****44"},
		{"10 digits nsn", "9121234567", "912****567"},
		{"10 digits landline", "0212233445", "021****445"},
		{"11 national mobile", "09121234567", "0912****567"},
		{"11 national landline", "03131234567", "0313****567"},
		{"12 canonical mobile", "989121234567", "98912****567"},
		{"12 canonical landline", "983131234567", "98313****567"},
		{"13 plus", "+989121234567", "+98912****567"},
		{"14 double zero", "00989121234567", "0098912****567"},
		{"formatted", "+98 912 123 4567", "+98 912 *** *567"},
		{"formatted national", "0912-123-4567", "0912-***-*567"},
		{"persian digits", "۰۹۱۲۱۲۳۴۵۶۷", "۰۹۱۲****۵۶۷"},
		{"list of numbers", "09121234567,09351234567", "091********,*********67"},
		{"text around", "tel: 09121234567", "tel: 0912****567"},
	}
	for _, c := range cases {
		if got := MaskMSISDN(c.in); got != c.want {
			t.Errorf("%s: MaskMSISDN(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestMaskMSISDNHidesEnough checks the privacy floor for every length:
// inputs with 8+ digits hide at least 4 of their last 10 digits (the
// national significant number; longer inputs only add a country prefix),
// inputs with 15+ digits show at most 5 digits, and shorter inputs reveal
// nothing.
func TestMaskMSISDNHidesEnough(t *testing.T) {
	for n := 0; n <= 30; n++ {
		in := strings.Repeat("7", n)
		out := MaskMSISDN(in)
		if len([]rune(out)) != n {
			t.Fatalf("len %d: output length %d", n, len(out))
		}
		hidden := strings.Count(out, "*")
		nsn := out[max(0, n-10):]
		switch {
		case n < 8 && hidden != n:
			t.Errorf("len %d: %q must be fully masked", n, out)
		case n >= 8 && strings.Count(nsn, "*") < 4:
			t.Errorf("len %d: %q hides fewer than 4 of the last 10 digits", n, out)
		case n >= 15 && n-hidden > 5:
			t.Errorf("len %d: %q shows %d digits", n, out, n-hidden)
		}
	}
}

func TestMSISDNAttr(t *testing.T) {
	var buf bytes.Buffer
	log := NewWithWriter(&buf, "info", "json")
	log.Info("sent", MSISDN("to", "989121234567"))
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["to"] != "98912****567" {
		t.Fatalf("to = %v", rec["to"])
	}
}

func TestNewWithWriterLevelAndFormat(t *testing.T) {
	cases := []struct {
		level, format string
		debugOn       bool
		wantJSON      bool
	}{
		{"debug", "json", true, true},
		{"info", "text", false, false},
		{"WARN", "TEXT", false, false},
		{"bogus", "", false, true},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		log := NewWithWriter(&buf, c.level, c.format)
		if got := log.Enabled(t.Context(), slog.LevelDebug); got != c.debugOn {
			t.Errorf("level %q: debug enabled = %t", c.level, got)
		}
		log.Error("x")
		if isJSON := strings.HasPrefix(buf.String(), "{"); isJSON != c.wantJSON {
			t.Errorf("format %q: output %q", c.format, buf.String())
		}
	}
}
