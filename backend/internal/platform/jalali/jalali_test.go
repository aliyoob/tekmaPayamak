package jalali

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestKnownDates(t *testing.T) {
	cases := []struct {
		g          [3]int
		jy, jm, jd int
	}{
		{[3]int{2024, 8, 7}, 1403, 5, 17},   // example used in PishgamRayan docs
		{[3]int{2026, 12, 1}, 1405, 9, 10},  // 10 Azar 1405
		{[3]int{2025, 3, 21}, 1404, 1, 1},   // Nowruz 1404
		{[3]int{2024, 3, 20}, 1403, 1, 1},   // Nowruz 1403
		{[3]int{2025, 3, 20}, 1403, 12, 30}, // 1403 is leap
		{[3]int{2021, 3, 20}, 1399, 12, 30}, // 1399 is leap
		{[3]int{2023, 3, 21}, 1402, 1, 1},
		{[3]int{1979, 2, 11}, 1357, 11, 22},
		{[3]int{2000, 1, 1}, 1378, 10, 11},
	}
	for _, c := range cases {
		got := FromGregorian(c.g[0], c.g[1], c.g[2])
		if got != (Date{c.jy, c.jm, c.jd}) {
			t.Errorf("FromGregorian(%v) = %v, want %d/%d/%d", c.g, got, c.jy, c.jm, c.jd)
		}
		gy, gm, gd, err := ToGregorian(c.jy, c.jm, c.jd)
		if err != nil || [3]int{gy, gm, gd} != c.g {
			t.Errorf("ToGregorian(%d/%d/%d) = %d-%d-%d %v, want %v", c.jy, c.jm, c.jd, gy, gm, gd, err, c.g)
		}
	}
}

func TestLeapYears(t *testing.T) {
	for _, y := range []int{1395, 1399, 1403, 1408} {
		if !IsLeap(y) {
			t.Errorf("%d should be leap", y)
		}
	}
	for _, y := range []int{1400, 1401, 1402, 1404, 1405} {
		if IsLeap(y) {
			t.Errorf("%d should not be leap", y)
		}
	}
	if _, _, _, err := ToGregorian(1404, 12, 30); err == nil {
		t.Error("1404/12/30 must be invalid")
	}
}

func TestRoundTripEveryDay(t *testing.T) {
	d := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)
	for ; d.Before(end); d = d.AddDate(0, 0, 1) {
		j := FromGregorian(d.Year(), int(d.Month()), d.Day())
		gy, gm, gd, err := ToGregorian(j.Year, j.Month, j.Day)
		if err != nil || gy != d.Year() || gm != int(d.Month()) || gd != d.Day() {
			t.Fatalf("round trip failed for %s: %v -> %d-%d-%d (%v)", d.Format("2006-01-02"), j, gy, gm, gd, err)
		}
	}
}

// refLeap is an independent leap rule: the 33-year arithmetic cycle, which
// coincides with the astronomical Solar Hijri calendar for 1210..1634.
func refLeap(jy int) bool {
	switch jy % 33 {
	case 1, 5, 9, 13, 17, 22, 26, 30:
		return true
	}
	return false
}

func refMonthLen(jy, jm int) int {
	switch {
	case jm <= 6:
		return 31
	case jm <= 11:
		return 30
	case refLeap(jy):
		return 30
	default:
		return 29
	}
}

// refNowruz returns 1 Farvardin of jy by counting whole years from the
// anchor 1403/01/01 = 2024-03-20 with the independent leap rule.
func refNowruz(jy int) time.Time {
	d := time.Date(2024, time.March, 20, 0, 0, 0, 0, time.UTC)
	for y := 1403; y < jy; y++ {
		d = d.AddDate(0, 0, 365+boolInt(refLeap(y)))
	}
	for y := 1403; y > jy; y-- {
		d = d.AddDate(0, 0, -(365 + boolInt(refLeap(y-1))))
	}
	return d
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestAgainstIndependentCalendar checks every day of 1300..1500 (the Parse
// window) against an independent day-counting implementation, in both
// directions and through Format/Parse/FromTime.
func TestAgainstIndependentCalendar(t *testing.T) {
	// Cross-check the reference itself against well-known dates.
	for _, c := range []struct {
		jy   int
		want string
	}{{1358, "1979-03-21"}, {1379, "2000-03-20"}, {1402, "2023-03-21"}, {1404, "2025-03-21"}, {1405, "2026-03-21"}} {
		if got := refNowruz(c.jy).Format(time.DateOnly); got != c.want {
			t.Fatalf("reference Nowruz %d = %s, want %s", c.jy, got, c.want)
		}
	}

	g := refNowruz(MinWireYear)
	days := 0
	for jy := MinWireYear; jy <= MaxWireYear; jy++ {
		if IsLeap(jy) != refLeap(jy) {
			t.Fatalf("IsLeap(%d) = %t, reference %t", jy, IsLeap(jy), refLeap(jy))
		}
		for jm := 1; jm <= 12; jm++ {
			if MonthLength(jy, jm) != refMonthLen(jy, jm) {
				t.Fatalf("MonthLength(%d, %d) = %d, reference %d", jy, jm, MonthLength(jy, jm), refMonthLen(jy, jm))
			}
			for jd := 1; jd <= refMonthLen(jy, jm); jd++ {
				days++
				want := Date{jy, jm, jd}
				gy, gm, gd, err := ToGregorian(jy, jm, jd)
				if err != nil || gy != g.Year() || gm != int(g.Month()) || gd != g.Day() {
					t.Fatalf("ToGregorian(%v) = %d-%d-%d %v, reference %s", want, gy, gm, gd, err, g.Format(time.DateOnly))
				}
				if got := FromGregorian(g.Year(), int(g.Month()), g.Day()); got != want {
					t.Fatalf("FromGregorian(%s) = %v, reference %v", g.Format(time.DateOnly), got, want)
				}
				// Noon avoids historical DST gaps at midnight.
				s := fmt.Sprintf("%04d/%02d/%02d 12:00:00", jy, jm, jd)
				instant := time.Date(g.Year(), g.Month(), g.Day(), 12, 0, 0, 0, Tehran())
				p, err := Parse(s)
				if err != nil || !p.Equal(instant) {
					t.Fatalf("Parse(%q) = %v %v, want %v", s, p, err, instant.UTC())
				}
				if f := Format(instant); f != s {
					t.Fatalf("Format(%v) = %q, want %q", instant, f, s)
				}
				if got := FromTime(instant); got != want {
					t.Fatalf("FromTime(%v) = %v, want %v", instant, got, want)
				}
				g = g.AddDate(0, 0, 1)
			}
		}
		if Valid(jy, 12, 30) != refLeap(jy) {
			t.Fatalf("Valid(%d/12/30) = %t, want %t", jy, Valid(jy, 12, 30), refLeap(jy))
		}
	}
	if days < 73000 {
		t.Fatalf("only %d days checked", days)
	}
}

func TestParse(t *testing.T) {
	utc := func(y int, m time.Month, d, hh, mm, ss, ns int) time.Time {
		return time.Date(y, m, d, hh, mm, ss, ns, time.UTC)
	}
	// 1403/05/17 10:30:00 Tehran (+03:30) == 2024-08-07 07:00:00 UTC
	ok := []struct {
		in   string
		want time.Time
	}{
		{"1403/05/17 10:30:00", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"۱۴۰۳/۰۵/۱۷ ۱۰:۳۰:۰۰", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"١٤٠٣/٠٥/١٧ ١٠:٣٠:٠٠", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"1403/05/17T10:30:00", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"  1403/05/17 10:30:00\n", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"1403/05/17 10:30", utc(2024, 8, 7, 7, 0, 0, 0)},
		{"1403/5/7 9:5:3", utc(2024, 7, 28, 5, 35, 3, 0)},
		{"1403/05/17", utc(2024, 8, 6, 20, 30, 0, 0)},
		{"1403/05/17 10:30:00.5", utc(2024, 8, 7, 7, 0, 0, 500000000)},
		{"1403/05/17 10:30:00.123456789", utc(2024, 8, 7, 7, 0, 0, 123456789)},
		{"1403/12/30 23:59:59", utc(2025, 3, 20, 20, 29, 59, 0)},
		{"1300/01/01", time.Date(1921, 3, 21, 0, 0, 0, 0, Tehran()).UTC()},
		{"1500/12/29 00:00:00", time.Date(2122, 3, 20, 0, 0, 0, 0, Tehran()).UTC()},
	}
	for _, c := range ok {
		got, err := Parse(c.in)
		if err != nil || !got.Equal(c.want) || got.Location() != time.UTC {
			t.Errorf("Parse(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}

	bad := []struct {
		in   string
		want error
	}{
		{"", ErrInvalidFormat},
		{"abc", ErrInvalidFormat},
		{"1403-05-17 10:30:00", ErrInvalidFormat},
		{"1403/05/17 24:00:00", ErrInvalidFormat},
		{"1403/05/17 10:60:00", ErrInvalidFormat},
		{"1403/05/17 10:30:60", ErrInvalidFormat},
		{"1403/05/17 10", ErrInvalidFormat},
		{"1403/05/17 10:30:00:00", ErrInvalidFormat},
		{"+1403/+05/+17", ErrInvalidFormat},
		{"-1403/05/17", ErrInvalidFormat},
		{"1403/05/17 10:30:-0", ErrInvalidFormat},
		{"1403/05/17 +10:30:00", ErrInvalidFormat},
		{"1403/05/17 10:30:00.abc", ErrInvalidFormat},
		{"1403/05/17 10:30:00.", ErrInvalidFormat},
		{"1403/05/17 10:30:00.1234567890", ErrInvalidFormat},
		{"1403/05/17 10:30:00 +0330", ErrInvalidFormat},
		{"1403/05/17 10:30:00Z", ErrInvalidFormat},
		{"1403/005/17", ErrInvalidFormat},
		{"1403//17", ErrInvalidFormat},
		{"0/1/1", ErrInvalidFormat},
		{"14031/01/01", ErrInvalidFormat},
		{"1403/13/01 00:00:00", ErrInvalidDate},
		{"1403/00/01", ErrInvalidDate},
		{"1404/12/30", ErrInvalidDate},
		{"1403/07/31", ErrInvalidDate},
		{"2024/08/07 10:30:00", ErrInvalidDate}, // Gregorian in Jalali shape
		{"1299/12/29", ErrInvalidDate},
		{"1501/01/01", ErrInvalidDate},
		{"0621/01/01", ErrInvalidDate},
	}
	for _, c := range bad {
		if got, err := Parse(c.in); !errors.Is(err, c.want) {
			t.Errorf("Parse(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		in   time.Time
		want string
	}{
		{time.Date(2024, 8, 7, 7, 0, 0, 0, time.UTC), "1403/05/17 10:30:00"},
		{time.Date(2024, 8, 7, 7, 0, 0, 999999999, time.UTC), "1403/05/17 10:30:00"},
		{time.Date(2025, 3, 20, 20, 30, 0, 0, time.UTC), "1404/01/01 00:00:00"},
		{time.Date(2025, 3, 20, 20, 29, 59, 0, time.UTC), "1403/12/30 23:59:59"},
		// Historical DST is kept from the tz database: summer 2021 was +04:30.
		{time.Date(2021, 7, 1, 7, 30, 0, 0, time.UTC), "1400/04/10 12:00:00"},
		{time.Date(2026, 7, 1, 7, 30, 0, 0, time.UTC), "1405/04/10 11:00:00"},
	}
	for _, c := range cases {
		if got := Format(c.in); got != c.want {
			t.Errorf("Format(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func loadStaleFixture(t *testing.T) *time.Location {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "tehran_stale.tzif"))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocationFromTZData(tehranName, data)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture must really be stale, or the tests below prove nothing.
	if _, off := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC).In(loc).Zone(); off != 16200 {
		t.Fatalf("fixture summer 2026 offset = %d, want 16200", off)
	}
	return loc
}

func offsetAt(loc *time.Location, t time.Time) int {
	_, off := t.In(loc).Zone()
	return off
}

func TestResolveTehranStaleHost(t *testing.T) {
	stale := loadStaleFixture(t)
	res := resolveTehran(stale, nil)
	if res.diag == nil {
		t.Fatal("stale tz data must be reported")
	}
	cases := []struct {
		at   time.Time
		want int
	}{
		{time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), 12344}, // LMT +03:25:44
		{time.Date(2021, 7, 1, 0, 0, 0, 0, time.UTC), 16200}, // real historical DST
		{time.Date(2022, 7, 1, 0, 0, 0, 0, time.UTC), 16200}, // the last DST summer
		{fixedSince.Add(-time.Second), 16200},
		{fixedSince, 12600},
		{time.Date(2023, 7, 1, 0, 0, 0, 0, time.UTC), 12600},
		{time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), 12600},
		{time.Date(2099, 7, 1, 0, 0, 0, 0, time.UTC), 12600},
	}
	for _, c := range cases {
		if got := offsetAt(res.loc, c.at); got != c.want {
			t.Errorf("offset at %s = %d, want %d", c.at.Format(time.RFC3339), got, c.want)
		}
	}
	// The reproduction from the review: stale data shifted these by 1h.
	if got, err := parseIn("1405/05/17 10:30:00", res.loc); err != nil || !got.Equal(time.Date(2026, 8, 8, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("parseIn = %v %v, want 2026-08-08T07:00Z", got, err)
	}
	if got := formatIn(time.Date(2026, 8, 8, 7, 0, 0, 0, time.UTC), res.loc); got != "1405/05/17 10:30:00" {
		t.Errorf("formatIn = %q", got)
	}
	// With the raw stale location the bug is visible, proving the fixture.
	if got := formatIn(time.Date(2026, 8, 8, 7, 0, 0, 0, time.UTC), stale); got != "1405/05/17 11:30:00" {
		t.Errorf("raw stale formatIn = %q, want the 1h-shifted value", got)
	}
}

// TestSynthesizedMatchesBase verifies that before fixedSince the synthesized
// location is indistinguishable from the tz database it was built from.
func TestSynthesizedMatchesBase(t *testing.T) {
	host, err := time.LoadLocation(tehranName)
	if err != nil {
		t.Skipf("no tz data: %v", err)
	}
	bases := map[string]*time.Location{"host": host, "stale": loadStaleFixture(t)}
	for name, base := range bases {
		t.Run(name, func(t *testing.T) {
			res := resolveTehran(base, nil)
			check := func(at time.Time) {
				bn, bo := at.In(base).Zone()
				ln, lo := at.In(res.loc).Zone()
				if bn != ln || bo != lo || at.In(base).IsDST() != at.In(res.loc).IsDST() {
					t.Fatalf("at %s: base %s/%d, synthesized %s/%d", at.Format(time.RFC3339), bn, bo, ln, lo)
				}
			}
			for at := time.Date(1880, 1, 1, 0, 0, 0, 0, time.UTC); at.Before(fixedSince); at = at.Add(6 * time.Hour) {
				check(at)
			}
			// Every transition instant and the second before it. ZoneBounds
			// can report bounds that do not advance in rule-based periods;
			// step over those.
			transitions := 0
			cur := time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC).In(base)
			for cur.Before(fixedSince) {
				_, end := cur.ZoneBounds()
				if end.IsZero() {
					break
				}
				if !end.After(cur) {
					cur = cur.Add(24 * time.Hour)
					continue
				}
				if end.Before(fixedSince) {
					check(end)
					check(end.Add(-time.Second))
					transitions++
				}
				cur = end.In(base)
			}
			if transitions < 10 {
				t.Fatalf("only %d transitions checked", transitions)
			}
		})
	}
}

func TestResolveTehranWithoutTZData(t *testing.T) {
	res := resolveTehran(nil, errors.New("no zoneinfo"))
	if res.diag == nil {
		t.Fatal("missing tz data must be reported")
	}
	for _, at := range []time.Time{
		time.Date(1990, 7, 1, 0, 0, 0, 0, time.UTC),
		fixedSince,
		time.Date(2030, 7, 1, 0, 0, 0, 0, time.UTC),
	} {
		if got := offsetAt(res.loc, at); got != tehranOffset {
			t.Errorf("offset at %s = %d", at, got)
		}
	}
}

func TestResolveTehranForeignBase(t *testing.T) {
	// A base that disagrees completely is still overridden after fixedSince.
	res := resolveTehran(time.UTC, nil)
	if res.diag == nil {
		t.Fatal("disagreeing base must be reported")
	}
	if got := offsetAt(res.loc, fixedSince.Add(-time.Hour)); got != 0 {
		t.Errorf("before fixedSince offset = %d, want base's 0", got)
	}
	if got := offsetAt(res.loc, fixedSince); got != tehranOffset {
		t.Errorf("after fixedSince offset = %d", got)
	}
}

func TestCheckTZ(t *testing.T) {
	if got := offsetAt(Tehran(), time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)); got != tehranOffset {
		t.Fatalf("Tehran() summer offset = %d", got)
	}
	host, err := time.LoadLocation(tehranName)
	wantDiag := err != nil || checkAgreement(host) != nil
	if got := CheckTZ(); (got != nil) != wantDiag {
		t.Fatalf("CheckTZ() = %v, want diagnostic=%t", got, wantDiag)
	} else if got != nil {
		t.Logf("host diagnostic (expected on this host): %v", got)
	}
}

// TestStaleHostEndToEnd runs Tehran() in a subprocess whose ZONEINFO points
// at the stale fixture, which is how a stale host presents itself (Go reads
// ZONEINFO and the system zone directories before the embedded copy).
func TestStaleHostEndToEnd(t *testing.T) {
	if os.Getenv("JALALI_STALE_CHILD") == "1" {
		if err := CheckTZ(); err == nil {
			t.Fatal("CheckTZ must report the stale host data")
		}
		if got := Format(time.Date(2026, 8, 8, 7, 0, 0, 0, time.UTC)); got != "1405/05/17 10:30:00" {
			t.Fatalf("Format = %q", got)
		}
		if got, err := Parse("1405/05/17 10:30:00"); err != nil || !got.Equal(time.Date(2026, 8, 8, 7, 0, 0, 0, time.UTC)) {
			t.Fatalf("Parse = %v %v", got, err)
		}
		if got := FromTime(time.Date(2026, 3, 20, 20, 30, 0, 0, time.UTC)); got != (Date{1405, 1, 1}) {
			t.Fatalf("FromTime = %v", got)
		}
		return
	}
	if testing.Short() {
		t.Skip("spawns a subprocess")
	}
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("testdata", "tehran_stale.tzif"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "Asia"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Asia", "Tehran"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStaleHostEndToEnd$", "-test.count=1")
	cmd.Env = append(os.Environ(), "JALALI_STALE_CHILD=1", "ZONEINFO="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}
}

func TestEncodeTZifRejectsBadInput(t *testing.T) {
	if _, err := encodeTZif(tzType{abbr: "a\x00b"}, nil, tehranFooter); err == nil {
		t.Error("NUL in abbreviation must be rejected")
	}
	var trans []tzTransition
	for i := 0; i < 300; i++ {
		trans = append(trans, tzTransition{at: int64(i), typ: tzType{offset: int32(i), abbr: "X"}})
	}
	if _, err := encodeTZif(tzType{abbr: "LMT"}, trans, tehranFooter); err == nil {
		t.Error("more than 256 types must be rejected")
	}
}
