package pishgamrayan

import (
	"encoding/json"
	"testing"
	"time"
)

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestJalaliTimeMarshal(t *testing.T) {
	cases := []struct {
		in   time.Time
		want string
	}{
		{time.Time{}, `null`},
		// The guide's example; Tehran is +03:30 since 2022-09-21.
		{utc("2024-08-07T07:00:00Z"), `"1403/05/17 10:30:00"`},
		// Sub-second precision is truncated, never rounded up.
		{utc("2024-08-07T07:00:00.999Z"), `"1403/05/17 10:30:00"`},
		// Nowruz: 1403 is a leap year (Esfand has 30 days).
		{utc("2025-03-20T20:29:59Z"), `"1403/12/30 23:59:59"`},
		{utc("2025-03-20T20:30:00Z"), `"1404/01/01 00:00:00"`},
		// Gregorian new year is an ordinary Jalali day.
		{utc("2025-12-31T20:30:00Z"), `"1404/10/11 00:00:00"`},
	}
	for _, tc := range cases {
		b, err := json.Marshal(At(tc.in))
		if err != nil || string(b) != tc.want {
			t.Errorf("Marshal(%s) = %s, %v; want %s", tc.in, b, err, tc.want)
		}
	}
	// omitzero drops a zero JalaliTime.
	b, _ := json.Marshal(SendRequest{SenderNumber: "1"})
	if string(b) != `{"senderNumber":"1","messageBodies":null,"recipientNumbers":null}` {
		t.Errorf("omitzero: %s", b)
	}
}

func TestParseTime(t *testing.T) {
	cases := []struct {
		in   string
		want string // RFC 3339 UTC, "" = error
	}{
		{"1403/05/17 10:30:00", "2024-08-07T07:00:00Z"},
		{" ۱۴۰۳/۰۵/۱۷ ۱۰:۳۰:۰۰ ", "2024-08-07T07:00:00Z"},
		{"1403/5/7 9:05", "2024-07-28T05:35:00Z"},
		{"1403/05/17T10:30:00.250", "2024-08-07T07:00:00.25Z"},
		{"1403/12/30 23:59:59", "2025-03-20T20:29:59Z"},
		{"1404/01/01", "2025-03-20T20:30:00Z"},
		// Before 2022 Iran had DST (+04:30 in summer).
		{"1400/03/01 10:00:00", "2021-05-22T05:30:00Z"},
		{"1400/10/01 10:00:00", "2021-12-22T06:30:00Z"},
		// ISO fallbacks (format of response fields is undocumented).
		{"2024-08-07T07:00:00Z", "2024-08-07T07:00:00Z"},
		{"2024-08-07T10:30:00+03:30", "2024-08-07T07:00:00Z"},
		{"2024-08-07T10:30:00", "2024-08-07T07:00:00Z"},
		{"2024-08-07 10:30:00.5", "2024-08-07T07:00:00.5Z"},
		// Rejected: impossible dates, Gregorian in Jalali shape, garbage.
		{"1404/12/30 10:00:00", ""}, // 1404 is not leap
		{"2024/08/07 10:30:00", ""},
		{"1403/13/01", ""},
		{"yesterday", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got, err := ParseTime(tc.in)
		if tc.want == "" {
			if err == nil {
				t.Errorf("ParseTime(%q) = %s, want error", tc.in, got)
			}
			continue
		}
		if err != nil || !got.Equal(utc(tc.want)) || got.Location() != time.UTC {
			t.Errorf("ParseTime(%q) = %s, %v; want %s", tc.in, got, err, tc.want)
		}
	}
}

func TestJalaliTimeUnmarshal(t *testing.T) {
	var v struct {
		A, B, C JalaliTime
	}
	if err := json.Unmarshal([]byte(`{"A":"1403/05/17 10:30:00","B":"","C":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if !v.A.Equal(utc("2024-08-07T07:00:00Z")) || !v.B.IsZero() || !v.C.IsZero() {
		t.Errorf("%+v", v)
	}
	if err := json.Unmarshal([]byte(`{"A":"nope"}`), &v); err == nil {
		t.Error("bad time accepted")
	}
	if err := json.Unmarshal([]byte(`{"A":5}`), &v); err == nil {
		t.Error("number accepted")
	}
}

func TestJalaliDate(t *testing.T) {
	if (JalaliDate{}).String() != "" {
		t.Error("zero date")
	}
	// 2024-08-07 23:59 Tehran is still 1403/05/17.
	if got := (JalaliDate{utc("2024-08-07T20:29:00Z")}).String(); got != "1403/05/17" {
		t.Errorf("got %s", got)
	}
	if got := (JalaliDate{utc("2024-08-07T20:30:00Z")}).String(); got != "1403/05/18" {
		t.Errorf("got %s", got)
	}
}

func TestFlexString(t *testing.T) {
	var v struct{ A, B, C FlexString }
	if err := json.Unmarshal([]byte(`{"A":"01374","B":1374,"C":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != "01374" || v.B != "1374" || v.C != "" {
		t.Errorf("%+v", v)
	}
}
