package settings

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"tekmapayamak/internal/platform/jalali"
)

// tehran builds an instant from Tehran wall-clock time.
func tehran(day, hour, minute, sec int) time.Time {
	return time.Date(2026, time.December, day, hour, minute, sec, 0, jalali.Tehran())
}

func TestWindowContains(t *testing.T) {
	day := Window{Start: 8 * 60, End: 22 * 60}
	night := Window{Start: 22 * 60, End: 6 * 60}
	tests := []struct {
		name string
		w    Window
		at   time.Time
		want bool
	}{
		{"before start", day, tehran(1, 7, 59, 59), false},
		{"at start", day, tehran(1, 8, 0, 0), true},
		{"midday", day, tehran(1, 13, 30, 0), true},
		{"last second", day, tehran(1, 21, 59, 59), true},
		{"at end (exclusive)", day, tehran(1, 22, 0, 0), false},
		{"utc input converted", day, time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC), true}, // 08:00 Tehran
		{"utc input before", day, time.Date(2026, 12, 1, 4, 29, 0, 0, time.UTC), false},   // 07:59 Tehran
		{"wrap: late night", night, tehran(1, 23, 0, 0), true},
		{"wrap: early morning", night, tehran(1, 5, 59, 0), true},
		{"wrap: at end", night, tehran(1, 6, 0, 0), false},
		{"wrap: midday", night, tehran(1, 12, 0, 0), false},
		{"all day", Window{0, MinutesPerDay}, tehran(1, 23, 59, 59), true},
		{"all day midnight", Window{0, MinutesPerDay}, tehran(1, 0, 0, 0), true},
		{"empty zero value", Window{}, tehran(1, 0, 0, 0), false},
		{"empty", Window{600, 600}, tehran(1, 10, 0, 0), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.w.Contains(tt.at); got != tt.want {
				t.Errorf("%+v.Contains(%s) = %v, want %v", tt.w, tt.at, got, tt.want)
			}
		})
	}
}

func TestWindowNext(t *testing.T) {
	day := Window{Start: 8 * 60, End: 22 * 60}
	night := Window{Start: 22 * 60, End: 6 * 60}
	tests := []struct {
		name   string
		w      Window
		at     time.Time
		want   time.Time
		wantOK bool
	}{
		{"inside returns t", day, tehran(1, 10, 15, 30), tehran(1, 10, 15, 30), true},
		{"before start same day", day, tehran(1, 7, 59, 30), tehran(1, 8, 0, 0), true},
		{"after end next day", day, tehran(1, 22, 0, 0), tehran(2, 8, 0, 0), true},
		{"just after midnight", day, tehran(2, 0, 5, 0), tehran(2, 8, 0, 0), true},
		{"month rollover", day, tehran(31, 23, 0, 0), time.Date(2027, 1, 1, 8, 0, 0, 0, jalali.Tehran()), true},
		{"wrap: midday to tonight", night, tehran(1, 12, 0, 0), tehran(1, 22, 0, 0), true},
		{"wrap: at end", night, tehran(1, 6, 0, 0), tehran(1, 22, 0, 0), true},
		{"wrap: inside after midnight", night, tehran(1, 2, 0, 0), tehran(1, 2, 0, 0), true},
		{"empty", Window{}, tehran(1, 12, 0, 0), time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.w.Next(tt.at)
			if ok != tt.wantOK || !got.Equal(tt.want) {
				t.Fatalf("Next(%s) = %s, %v; want %s, %v", tt.at, got, ok, tt.want, tt.wantOK)
			}
			if ok {
				if got.Location() != time.UTC {
					t.Errorf("Next returned location %s, want UTC", got.Location())
				}
				if !tt.w.Contains(got) {
					t.Errorf("Next result %s is not inside the window", got)
				}
				if got.Before(tt.at) {
					t.Errorf("Next result %s is before %s", got, tt.at)
				}
			}
		})
	}
}

func TestWindowValidate(t *testing.T) {
	tests := []struct {
		w       Window
		wantErr bool
	}{
		{Window{480, 1320}, false},
		{Window{1320, 360}, false},
		{Window{0, MinutesPerDay}, false},
		{Window{}, false},
		{Window{-1, 10}, true},
		{Window{MinutesPerDay, 10}, true},
		{Window{0, MinutesPerDay + 1}, true},
		{Window{0, -5}, true},
	}
	for _, tt := range tests {
		err := tt.w.Validate()
		if (err != nil) != tt.wantErr {
			t.Errorf("%+v.Validate() = %v, wantErr %v", tt.w, err, tt.wantErr)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v.Validate() error %v does not wrap ErrInvalid", tt.w, err)
		}
	}
}

func TestSettingsValidate(t *testing.T) {
	if err := Defaults().Validate(); err != nil {
		t.Fatalf("Defaults().Validate() = %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*Settings)
	}{
		{"bad window", func(s *Settings) { s.AdvertisingWindow.End = 2000 }},
		{"zero daily limit", func(s *Settings) { s.DefaultDailyMessageLimit = 0 }},
		{"negative tps", func(s *Settings) { s.DefaultMaxTPS = -1 }},
		{"non-canonical mobile", func(s *Settings) { s.AlertMobiles = []string{"09121234567"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Defaults()
			tt.mutate(&s)
			if err := s.Validate(); !errors.Is(err, ErrInvalid) {
				t.Errorf("Validate() = %v, want ErrInvalid", err)
			}
		})
	}
	ok := Defaults()
	ok.AlertMobiles = []string{"989121234567"}
	if err := ok.Validate(); err != nil {
		t.Errorf("Validate() with canonical mobile = %v", err)
	}
}

func TestWindowJSONShape(t *testing.T) {
	b, err := json.Marshal(Window{Start: 480, End: 1320})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"start":480,"end":1320}`; got != want {
		t.Errorf("json = %s, want %s (documented app_settings shape)", got, want)
	}
}
