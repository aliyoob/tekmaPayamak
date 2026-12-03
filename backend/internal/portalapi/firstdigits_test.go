package portalapi

import "testing"

func TestFirstDigits(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"کد ورود شما: ۱۲۳۴۵ تکما", 5, "12345"},
		{"code 54321", 5, "54321"},
		{"0912 code 12345", 5, "12345"},
		{"123456", 5, ""},
		{"no code", 5, ""},
	} {
		if got := firstDigits(c.in, c.n); got != c.want {
			t.Errorf("firstDigits(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
