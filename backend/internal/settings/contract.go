package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
)

// MinutesPerDay is the exclusive upper bound of a minute-of-day value and
// the largest valid Window.End.
const MinutesPerDay = 24 * 60

// ErrInvalid wraps every validation error returned by Validate methods.
var ErrInvalid = errors.New("settings: invalid")

// Window is a daily time interval in Asia/Tehran local time. Start and End
// are minutes after local midnight; the interval is half-open [Start, End)
// at minute granularity (seconds are ignored, so with End = 22:00 a send at
// 21:59:59 is inside and 22:00:00 is outside).
//
//   - Start < End: the window lies within one day, e.g. {480, 1320} = 08:00–22:00.
//   - Start > End: the window wraps past midnight, e.g. {1320, 360} = 22:00–06:00.
//   - Start == End: the window is empty (never open). The zero value is
//     therefore closed, so a missing setting fails closed.
//   - {0, 1440} is open all day.
//
// Valid ranges: 0 <= Start < 1440, 0 <= End <= 1440.
type Window struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Validate reports whether the bounds are in range.
func (w Window) Validate() error {
	if w.Start < 0 || w.Start >= MinutesPerDay {
		return fmt.Errorf("%w: window start %d not in [0, %d)", ErrInvalid, w.Start, MinutesPerDay)
	}
	if w.End < 0 || w.End > MinutesPerDay {
		return fmt.Errorf("%w: window end %d not in [0, %d]", ErrInvalid, w.End, MinutesPerDay)
	}
	return nil
}

// Empty reports whether the window is never open.
func (w Window) Empty() bool { return w.Start == w.End }

// Contains reports whether instant t (any location) falls inside the
// window in Tehran local time.
func (w Window) Contains(t time.Time) bool {
	lt := t.In(jalali.Tehran())
	m := lt.Hour()*60 + lt.Minute()
	switch {
	case w.Start < w.End:
		return m >= w.Start && m < w.End
	case w.Start > w.End:
		return m >= w.Start || m < w.End
	default:
		return false
	}
}

// Next returns the earliest instant at or after t at which the window is
// open, in UTC: t itself when Contains(t), otherwise the next window start.
// ok is false (and the time is zero) when the window is empty. Messaging
// uses it to schedule DEFERRED advertising messages.
func (w Window) Next(t time.Time) (next time.Time, ok bool) {
	if w.Empty() {
		return time.Time{}, false
	}
	if w.Contains(t) {
		return t.UTC(), true
	}
	loc := jalali.Tehran()
	lt := t.In(loc)
	// Outside the window the next opening is always a Start boundary:
	// today's if it is still ahead, otherwise tomorrow's.
	start := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, w.Start, 0, 0, loc)
	if !start.After(t) {
		start = time.Date(lt.Year(), lt.Month(), lt.Day()+1, 0, w.Start, 0, 0, loc)
	}
	return start.UTC(), true
}

// Settings are the system-wide values consumers need. All fields are
// effective values: Reader.Get fills keys that were never saved from
// Defaults, so consumers never see a zero value they must interpret.
type Settings struct {
	// AdvertisingWindow is when advertising-class lines (lines.ClassAdvertising)
	// may send. Messaging defers (DEFERRED) advertising messages outside
	// it before they reach a provider; service and OTP traffic ignore it.
	AdvertisingWindow Window
	// DefaultDailyMessageLimit applies to tenants without an override
	// (always > 0). tenant.Directory.Get already resolves it into
	// Tenant.DailyMessageLimit; most consumers do not need it.
	DefaultDailyMessageLimit int64
	// DefaultMaxTPS applies to tenants without an override (always > 0);
	// resolved into Tenant.MaxTPS like DefaultDailyMessageLimit.
	DefaultMaxTPS int
	// BlockLinksOnAdvertising makes messaging reject (REJECTED_CONTENT)
	// advertising-class messages whose body contains a URL.
	BlockLinksOnAdvertising bool
	// AlertMobiles are canonical MSISDNs ("989XXXXXXXXX") that receive
	// operational alerts (circuit opened, provider credit low, …).
	AlertMobiles []string
	// RequireAdminTOTP makes two-step verification (TOTP) mandatory for
	// every admin: one without it enrolls at the next login and nobody can
	// turn theirs off. Off by default (each admin chooses).
	RequireAdminTOTP bool
}

// Validate checks every field. Core calls it before saving settings.
func (s Settings) Validate() error {
	if err := s.AdvertisingWindow.Validate(); err != nil {
		return err
	}
	if s.DefaultDailyMessageLimit <= 0 {
		return fmt.Errorf("%w: default daily message limit must be > 0", ErrInvalid)
	}
	if s.DefaultMaxTPS <= 0 {
		return fmt.Errorf("%w: default max tps must be > 0", ErrInvalid)
	}
	for _, m := range s.AlertMobiles {
		if !msisdn.IsCanonical(m) {
			return fmt.Errorf("%w: alert mobile is not a canonical MSISDN", ErrInvalid)
		}
	}
	return nil
}

// Defaults returns the built-in values Reader.Get uses for keys that were
// never saved. They are starting points, editable by admins with
// settings.manage: advertising 08:00–22:00 Tehran, 50,000 messages per day,
// 50 messages per second, links allowed, no alert recipients, two-step
// verification optional for admins.
func Defaults() Settings {
	return Settings{
		AdvertisingWindow:        Window{Start: 8 * 60, End: 22 * 60},
		DefaultDailyMessageLimit: 50_000,
		DefaultMaxTPS:            50,
		BlockLinksOnAdvertising:  false,
	}
}

// Storage keys in the app_settings table (key text, value jsonb). One row
// per key; the JSON shape of each value is given next to the key. Only
// core reads or writes these rows; they are listed here so the shape is
// fixed in one place.
const (
	KeyAdvertisingWindow        = "advertising_window"          // {"start": 480, "end": 1320} (Window)
	KeyDefaultDailyMessageLimit = "default_daily_message_limit" // JSON number
	KeyDefaultMaxTPS            = "default_max_tps"             // JSON number
	KeyBlockLinksOnAdvertising  = "block_links_on_advertising"  // JSON boolean
	KeyAlertMobiles             = "alert_mobiles"               // JSON array of canonical MSISDN strings
	KeyRequireAdminTOTP         = "require_admin_totp"          // JSON boolean
)

// Reader is the contract other modules (messaging, notify, tenant) use to
// read settings. Core implements it.
type Reader interface {
	// Get returns the current effective settings: saved values, with
	// Defaults for keys never saved. q may be the caller's transaction or
	// the pool. Implementations may serve a copy cached for a few seconds;
	// callers must not keep the result beyond one job or request, so admin
	// edits take effect promptly.
	Get(ctx context.Context, q db.Querier) (Settings, error)
}
