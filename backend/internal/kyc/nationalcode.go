package kyc

import (
	"strings"
	"time"

	"tekmapayamak/internal/platform/jalali"
)

// NormalizeDigits converts Persian and Arabic-Indic digits to ASCII and
// trims spaces and dashes (users paste "۰۰۱-۲۳۴۵۶۷-۸").
func NormalizeDigits(s string) string {
	s = jalali.NormalizeDigits(strings.TrimSpace(s))
	return strings.NewReplacer("-", "", " ", "", "‌", "").Replace(s)
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// ValidNationalCode reports whether s is a well-formed Iranian national
// code (کد ملی): 10 digits whose last digit is the mod-11 check digit,
// excluding the ten repeated-digit codes (0000000000 … 9999999999).
func ValidNationalCode(s string) bool {
	if len(s) != 10 || !allDigits(s) {
		return false
	}
	if strings.Count(s, s[:1]) == 10 {
		return false
	}
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(s[i]-'0') * (10 - i)
	}
	r := sum % 11
	check := int(s[9] - '0')
	if r < 2 {
		return check == r
	}
	return check == 11-r
}

// ValidCompanyID reports whether s is a well-formed national ID of a legal
// entity (شناسه ملی اشخاص حقوقی): 11 digits, digits 4–9 not all zero, and
// the check digit of the weighted sum (weights 29, 27, 23, 19, 17 with the
// tenth digit + 2 added to each digit).
func ValidCompanyID(s string) bool {
	if len(s) != 11 || !allDigits(s) || s[3:9] == "000000" {
		return false
	}
	d := int(s[9]-'0') + 2
	weights := [5]int{29, 27, 23, 19, 17}
	sum := 0
	for i := 0; i < 10; i++ {
		sum += (d + int(s[i]-'0')) * weights[i%5]
	}
	r := sum % 11
	if r == 10 {
		r = 0
	}
	return int(s[10]-'0') == r
}

// MaskNationalCode keeps the first two and the last two digits
// ("00******90"), for logs, the panel and audit entries.
func MaskNationalCode(s string) string {
	if len(s) < 5 {
		return strings.Repeat("*", len(s))
	}
	return s[:2] + strings.Repeat("*", len(s)-4) + s[len(s)-2:]
}

// ParseBirthDate parses a Jalali birth date "YYYY/MM/DD" (Latin or Persian
// digits). It must be a real date in the past.
func ParseBirthDate(s string, now time.Time) (jalali.Date, bool) {
	s = jalali.NormalizeDigits(strings.TrimSpace(s))
	if len(s) != 10 || s[4] != '/' || s[7] != '/' {
		return jalali.Date{}, false
	}
	t, err := jalali.Parse(s)
	if err != nil || !t.Before(now) {
		return jalali.Date{}, false
	}
	return jalali.FromTime(t), true
}

// AgeOn returns the age in full years of a person born on birth, at now
// (Tehran calendar).
func AgeOn(birth jalali.Date, now time.Time) int {
	today := jalali.FromTime(now)
	age := today.Year - birth.Year
	if today.Month < birth.Month || (today.Month == birth.Month && today.Day < birth.Day) {
		age--
	}
	return age
}

// MinimumAge is the youngest a verified account holder may be.
const MinimumAge = 18
