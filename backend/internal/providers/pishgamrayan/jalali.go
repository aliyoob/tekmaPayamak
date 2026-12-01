package pishgamrayan

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tekmapayamak/internal/platform/jalali"
)

// JalaliTime is an instant sent to PishgamRayan as a Jalali wall-clock
// string in Tehran time, "YYYY/MM/DD HH:MM:SS" (both guides, "فرمت تاریخ و
// زمان"). Sub-second precision is truncated. The zero value is omitted
// from requests (fields use omitzero) and decodes from "" or null.
type JalaliTime struct{ time.Time }

// At wraps t.
func At(t time.Time) JalaliTime { return JalaliTime{t} }

// MarshalJSON renders the Jalali string; the zero time marshals as null.
func (j JalaliTime) MarshalJSON() ([]byte, error) {
	if j.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(jalali.Format(j.Time))
}

// UnmarshalJSON parses the provider's time strings (see ParseTime).
func (j *JalaliTime) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil || strings.TrimSpace(*s) == "" {
		j.Time = time.Time{}
		return nil
	}
	t, err := ParseTime(*s)
	if err != nil {
		return err
	}
	j.Time = t
	return nil
}

// JalaliDate is a calendar day sent as "YYYY/MM/DD" (Tehran), e.g. the
// StartDateTime/EndDateTime query parameters of
// GetSmartSmsRequestDailyStatistics.
type JalaliDate struct{ time.Time }

// String renders the Jalali date, "" for the zero value.
func (d JalaliDate) String() string {
	if d.IsZero() {
		return ""
	}
	return jalali.FromTime(d.Time).String()
}

// ParseTime parses a time string returned by PishgamRayan and returns it in
// UTC. The guides document Jalali "YYYY/MM/DD HH:MM:SS" in Tehran time
// (jalali.Parse: Persian digits, missing seconds or a fraction are fine);
// because the exact format of response fields such as dateTimeReceive and
// statisticsDateTime is not documented, ISO 8601 Gregorian strings are
// accepted as a fallback (with an offset, or Tehran wall time without
// one).
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	t, jerr := jalali.Parse(s)
	if jerr == nil {
		return t, nil
	}
	norm := jalali.NormalizeDigits(s)
	if t, err := time.Parse(time.RFC3339Nano, norm); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, norm, jalali.Tehran()); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("pishgamrayan: unrecognised time %q: %w", s, errors.Join(jerr, errors.New("not ISO 8601 either")))
}
