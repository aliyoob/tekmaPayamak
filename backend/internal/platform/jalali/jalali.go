// Package jalali converts between time.Time and the Solar Hijri (Jalali)
// calendar used by Iranian upstream APIs and the admin UI.
//
// Rule: the database and all internal code use UTC time.Time. Jalali strings
// exist only at the edges — provider adapters (PishgamRayan sends and
// receives "YYYY/MM/DD HH:MM:SS" in Tehran local time) and UI rendering.
//
// # Time zone
//
// Iran abolished daylight saving time; the last DST period ended at
// 1401/06/31 24:00 +04:30 (2022-09-21T19:30:00Z). Tehran() therefore does not
// trust the host tz database for later instants: hosts with tzdata older than
// 2022b still apply +04:30 every summer, and Go prefers host zone files over
// the embedded time/tzdata copy. The rule implemented by Tehran() is:
//
//   - instants before 2022-09-21T19:30:00Z use the tz database (host files,
//     or Go's embedded copy when the host has none), so historical summer
//     times keep their real +04:30 offset;
//   - instants from 2022-09-21T19:30:00Z on are always +03:30.
//
// CheckTZ reports (for startup logs) when the host tz database disagrees with
// that rule or could not be loaded. If Iran ever changes its time rules again,
// this package must be updated; host tzdata will not be picked up.
//
// The calendar arithmetic is a port of the jalaali-js algorithm
// (https://github.com/jalaali/jalaali-js, MIT), valid for Jalali years
// -61..3177. Parse accepts only years MinWireYear..MaxWireYear.
package jalali

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // tz database for pre-2022 instants when the host has none
)

// Layout is the wire format used by PishgamRayan: "1403/05/17 10:30:00".
// It is descriptive only; use Format and Parse rather than time.Format.
const Layout = "YYYY/MM/DD HH:MM:SS"

// Year window accepted by Parse. It rejects Gregorian dates written in the
// Jalali shape ("2024/08/07" would otherwise be read as Jalali year 2024,
// about 620 years in the future) and other implausible wire values. The
// calendar functions (Valid, ToGregorian, FromGregorian) keep the full
// algorithm range -61..3177.
const (
	MinWireYear = 1300
	MaxWireYear = 1500
)

var (
	// ErrInvalidDate is returned for well-formed input naming a date that
	// does not exist or lies outside the supported year range.
	ErrInvalidDate = errors.New("jalali: invalid date")
	// ErrInvalidFormat is returned when the input is not shaped like
	// "YYYY/MM/DD[ HH:MM[:SS[.fraction]]]" or a time field is out of range.
	ErrInvalidFormat = errors.New("jalali: invalid format, want YYYY/MM/DD HH:MM:SS")
)

const (
	tehranName   = "Asia/Tehran"
	tehranAbbr   = "+0330"
	tehranOffset = 3*3600 + 30*60
	// tehranFooter is the POSIX TZ string for permanent +03:30.
	tehranFooter = "<+0330>-3:30"
)

// fixedSince is the first instant of Iran's permanent +03:30: the end of the
// last DST period, 1401/06/31 24:00 +04:30 (= 2022-09-22 00:00 +04:30).
var fixedSince = time.Date(2022, time.September, 21, 19, 30, 0, 0, time.UTC)

var (
	tzOnce sync.Once
	tz     tzResolution
)

// tzResolution is the outcome of building the Tehran location.
type tzResolution struct {
	loc  *time.Location
	diag error // nil when the tz database was loaded and agreed with the fixed rule
}

// Tehran returns the Asia/Tehran location used by every function of this
// package: the tz database for instants before 2022-09-21T19:30:00Z and a
// fixed +03:30 from then on (see the package documentation). The result does
// not depend on how current the host's tzdata is for any instant after DST
// was abolished. It is safe for concurrent use and computed once.
func Tehran() *time.Location {
	tzOnce.Do(func() { tz = resolveTehran(time.LoadLocation(tehranName)) })
	return tz.loc
}

// CheckTZ is a startup diagnostic. It returns nil when the tz database was
// loaded and agrees with Iran's permanent +03:30. A non-nil error means either
//   - the host tzdata is stale (pre-2022b) or otherwise disagrees: it has been
//     overridden, Tehran() is still correct, and the host package should be
//     updated; or
//   - no tz database could be loaded: Tehran() is a plain +03:30 zone, correct
//     from 2022-09-21T19:30:00Z on but one hour off for historical DST periods.
//
// Callers should log the error; it does not make Tehran() wrong for current
// or future instants.
func CheckTZ() error {
	Tehran()
	if _, off := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC).In(tz.loc).Zone(); off != tehranOffset {
		// Unreachable by construction; kept as a guard against regressions.
		return fmt.Errorf("jalali: Tehran() summer offset is %ds, want %ds", off, tehranOffset)
	}
	return tz.diag
}

// fixedTehran is a plain +03:30 zone, used when no tz database is available.
func fixedTehran() *time.Location { return time.FixedZone(tehranAbbr, tehranOffset) }

// resolveTehran builds the Tehran location from the tz database location
// base (or its load error). It is pure so it can be tested with fixtures.
func resolveTehran(base *time.Location, loadErr error) tzResolution {
	if loadErr != nil || base == nil {
		return tzResolution{
			loc: fixedTehran(),
			diag: fmt.Errorf("jalali: cannot load %s tz data (%v); using fixed +03:30 for all instants, "+
				"times before %s may be off by the historical DST hour", tehranName, loadErr, fixedSince.Format(time.RFC3339)),
		}
	}
	diag := checkAgreement(base)
	loc, err := synthesizeTehran(base)
	if err != nil {
		return tzResolution{
			loc:  fixedTehran(),
			diag: errors.Join(diag, fmt.Errorf("jalali: cannot build %s location: %w; using fixed +03:30 for all instants", tehranName, err)),
		}
	}
	return tzResolution{loc: loc, diag: diag}
}

// checkAgreement reports whether base matches permanent +03:30 after
// fixedSince, probing both halves of every year through 2037 (the horizon of
// stale tzdata rule tables).
func checkAgreement(base *time.Location) error {
	probes := []time.Time{fixedSince}
	for y := fixedSince.Year() + 1; y <= 2037; y++ {
		probes = append(probes,
			time.Date(y, time.January, 15, 12, 0, 0, 0, time.UTC),
			time.Date(y, time.July, 15, 12, 0, 0, 0, time.UTC))
	}
	for _, p := range probes {
		lt := p.In(base)
		if _, off := lt.Zone(); off != tehranOffset || lt.IsDST() {
			return fmt.Errorf("jalali: host tz database gives %s offset %ds (DST=%t) at %s, but Iran is +03:30 since %s "+
				"(tzdata older than 2022b?); overridden with fixed +03:30, update the host tzdata package",
				tehranName, off, lt.IsDST(), p.Format(time.DateOnly), fixedSince.Format(time.RFC3339))
		}
	}
	return nil
}

// tzType is one local-time type of the synthesized TZif data.
type tzType struct {
	offset int32
	isDST  bool
	abbr   string
}

// tzTransition switches to typ at Unix second at.
type tzTransition struct {
	at  int64
	typ tzType
}

// maxTransitions bounds the walk over base (Asia/Tehran has about 70).
const maxTransitions = 1000

// scanStart is where the walk over base begins; no zone (not even LMT
// bookkeeping) changes before it.
var scanStart = time.Date(1800, time.January, 1, 0, 0, 0, 0, time.UTC)

// scanStep is the probe interval of the walk. Transitions closer together
// than this would be missed; Asia/Tehran's are months apart.
const scanStep = 24 * time.Hour

// synthesizeTehran copies every zone transition of base before fixedSince and
// appends a final switch to permanent +03:30, encoded as TZif and loaded with
// time.LoadLocationFromTZData so callers get an ordinary *time.Location.
//
// Transitions are found by probing base daily and binary-searching each
// change to the second. time.Time.ZoneBounds is not used: for rule-based
// (footer) periods of slim TZif data it can report spurious year-end bounds
// that do not advance.
func synthesizeTehran(base *time.Location) (*time.Location, error) {
	typeAt := func(sec int64) tzType {
		t := time.Unix(sec, 0).In(base)
		abbr, off := t.Zone()
		return tzType{offset: int32(off), isDST: t.IsDST(), abbr: abbr}
	}
	cur, limit := scanStart.Unix(), fixedSince.Unix()-1
	curType := typeAt(cur)
	initial := curType
	var trans []tzTransition
	for cur < limit {
		next := min(cur+int64(scanStep/time.Second), limit)
		if typeAt(next) == curType {
			cur = next
			continue
		}
		// Invariant: typeAt(lo) == curType, typeAt(hi) != curType.
		lo, hi := cur, next
		for hi-lo > 1 {
			mid := lo + (hi-lo)/2
			if typeAt(mid) == curType {
				lo = mid
			} else {
				hi = mid
			}
		}
		if len(trans) == maxTransitions {
			return nil, fmt.Errorf("more than %d transitions before %s", maxTransitions, fixedSince.Format(time.RFC3339))
		}
		curType = typeAt(hi)
		trans = append(trans, tzTransition{at: hi, typ: curType})
		cur = hi
	}
	trans = append(trans, tzTransition{
		at:  fixedSince.Unix(),
		typ: tzType{offset: tehranOffset, abbr: tehranAbbr},
	})
	data, err := encodeTZif(initial, trans, tehranFooter)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocationFromTZData(tehranName, data)
	if err != nil {
		return nil, err
	}
	// Sanity: the synthesized zone must match base just before the switch and
	// be +03:30 from it on.
	before := fixedSince.Add(-time.Second)
	bn, bo := before.In(base).Zone()
	if ln, lo := before.In(loc).Zone(); ln != bn || lo != bo {
		return nil, fmt.Errorf("synthesized zone %s/%d differs from tz database %s/%d at %s", ln, lo, bn, bo, before.Format(time.RFC3339))
	}
	if _, off := fixedSince.In(loc).Zone(); off != tehranOffset {
		return nil, fmt.Errorf("synthesized zone offset %ds at %s, want %ds", off, fixedSince.Format(time.RFC3339), tehranOffset)
	}
	return loc, nil
}

// encodeTZif encodes a version 2 TZif file (RFC 8536). Type 0 is the initial
// type, used for instants before the first transition, and is never shared
// with a transition so time.LoadLocationFromTZData picks it for that range.
// The version 1 block is minimal (no transitions, one +03:30 type); readers
// of version 2+ data, including Go, skip it.
func encodeTZif(initial tzType, trans []tzTransition, footer string) ([]byte, error) {
	types := []tzType{initial}
	txIdx := make([]byte, len(trans))
	for i, tr := range trans {
		j := -1
		for k := 1; k < len(types); k++ {
			if types[k] == tr.typ {
				j = k
				break
			}
		}
		if j < 0 {
			types = append(types, tr.typ)
			j = len(types) - 1
		}
		if j > 255 {
			return nil, errors.New("tzif: more than 256 local time types")
		}
		txIdx[i] = byte(j)
	}
	var chars []byte
	abbrIdx := make(map[string]int, len(types))
	for _, t := range types {
		if _, ok := abbrIdx[t.abbr]; ok {
			continue
		}
		if strings.IndexByte(t.abbr, 0) >= 0 {
			return nil, fmt.Errorf("tzif: abbreviation %q contains NUL", t.abbr)
		}
		abbrIdx[t.abbr] = len(chars)
		chars = append(chars, t.abbr...)
		chars = append(chars, 0)
	}
	for _, i := range abbrIdx {
		if i > 255 {
			return nil, errors.New("tzif: abbreviation table too long")
		}
	}

	b := make([]byte, 0, 256+len(trans)*9)
	header := func(timecnt, typecnt, charcnt int) {
		b = append(b, "TZif2"...)
		b = append(b, make([]byte, 15)...)
		// isutcnt, isstdcnt, leapcnt, timecnt, typecnt, charcnt
		for _, n := range [...]int{0, 0, 0, timecnt, typecnt, charcnt} {
			b = binary.BigEndian.AppendUint32(b, uint32(n))
		}
	}
	ttinfo := func(off int32, dst bool, idx int) {
		b = binary.BigEndian.AppendUint32(b, uint32(off))
		if dst {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
		b = append(b, byte(idx))
	}

	// Version 1 block.
	header(0, 1, len(tehranAbbr)+1)
	ttinfo(tehranOffset, false, 0)
	b = append(b, tehranAbbr...)
	b = append(b, 0)

	// Version 2 block.
	header(len(trans), len(types), len(chars))
	for _, tr := range trans {
		b = binary.BigEndian.AppendUint64(b, uint64(tr.at))
	}
	b = append(b, txIdx...)
	for _, t := range types {
		ttinfo(t.offset, t.isDST, abbrIdx[t.abbr])
	}
	b = append(b, chars...)
	b = append(b, '\n')
	b = append(b, footer...)
	b = append(b, '\n')
	return b, nil
}

// Date is a Jalali calendar date.
type Date struct {
	Year, Month, Day int
}

// String formats the date as YYYY/MM/DD.
func (d Date) String() string { return fmt.Sprintf("%04d/%02d/%02d", d.Year, d.Month, d.Day) }

// FromTime returns the Jalali date of t in Tehran local time.
func FromTime(t time.Time) Date {
	lt := t.In(Tehran())
	return FromGregorian(lt.Year(), int(lt.Month()), lt.Day())
}

// Format renders t as "YYYY/MM/DD HH:MM:SS" in Tehran local time.
// Sub-second precision is dropped (truncated).
func Format(t time.Time) string { return formatIn(t, Tehran()) }

func formatIn(t time.Time, loc *time.Location) string {
	lt := t.In(loc)
	jy, jm, jd := gregorianToJalali(lt.Year(), int(lt.Month()), lt.Day())
	return fmt.Sprintf("%04d/%02d/%02d %02d:%02d:%02d", jy, jm, jd, lt.Hour(), lt.Minute(), lt.Second())
}

// Parse parses a Jalali wall-clock time in Tehran and returns it in UTC.
//
// Accepted shape: "YYYY/MM/DD[ HH:MM[:SS[.F]]]" where
//   - the year has exactly 4 digits and lies in MinWireYear..MaxWireYear;
//   - month, day, hour, minute and second have 1 or 2 digits;
//   - the optional fraction F has 1 to 9 digits and is kept as nanoseconds;
//   - "T" may replace the space; surrounding white space is ignored;
//   - Persian (۰-۹) and Arabic-Indic (٠-٩) digits are accepted.
//
// A missing time part means 00:00:00. Signs, empty fields, non-digit
// fractions and offsets are rejected with ErrInvalidFormat; impossible dates
// and years outside the window with ErrInvalidDate. Wall times inside a
// historical (pre-2022) DST gap or overlap resolve as time.Date does.
func Parse(s string) (time.Time, error) { return parseIn(s, Tehran()) }

func parseIn(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(NormalizeDigits(s))
	datePart, timePart, hasTime := strings.Cut(strings.Replace(s, "T", " ", 1), " ")
	ds := strings.Split(datePart, "/")
	if len(ds) != 3 {
		return time.Time{}, ErrInvalidFormat
	}
	y, ok1 := atoiDigits(ds[0], 4, 4)
	m, ok2 := atoiDigits(ds[1], 1, 2)
	d, ok3 := atoiDigits(ds[2], 1, 2)
	if !ok1 || !ok2 || !ok3 {
		return time.Time{}, ErrInvalidFormat
	}
	if y < MinWireYear || y > MaxWireYear {
		return time.Time{}, fmt.Errorf("%w: year %d outside %d..%d", ErrInvalidDate, y, MinWireYear, MaxWireYear)
	}
	hh, mm, ss, ns := 0, 0, 0, 0
	if hasTime {
		ts := strings.Split(strings.TrimSpace(timePart), ":")
		if len(ts) < 2 || len(ts) > 3 {
			return time.Time{}, ErrInvalidFormat
		}
		var okH, okM bool
		hh, okH = atoiDigits(ts[0], 1, 2)
		mm, okM = atoiDigits(ts[1], 1, 2)
		okS, okF := true, true
		if len(ts) == 3 {
			sec, frac, hasFrac := strings.Cut(ts[2], ".")
			ss, okS = atoiDigits(sec, 1, 2)
			if hasFrac {
				ns, okF = parseFraction(frac)
			}
		}
		if !okH || !okM || !okS || !okF || hh > 23 || mm > 59 || ss > 59 {
			return time.Time{}, ErrInvalidFormat
		}
	}
	gy, gm, gd, err := ToGregorian(y, m, d)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(gy, time.Month(gm), gd, hh, mm, ss, ns, loc).UTC(), nil
}

// atoiDigits parses s as an unsigned decimal of minLen..maxLen ASCII digits.
func atoiDigits(s string, minLen, maxLen int) (int, bool) {
	if len(s) < minLen || len(s) > maxLen {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// parseFraction converts 1..9 ASCII digits after the decimal point to
// nanoseconds ("5" -> 500000000).
func parseFraction(s string) (int, bool) {
	n, ok := atoiDigits(s, 1, 9)
	if !ok {
		return 0, false
	}
	for i := len(s); i < 9; i++ {
		n *= 10
	}
	return n, true
}

// ToGregorian converts a Jalali date to a Gregorian date. It returns an error
// wrapping ErrInvalidDate when the date does not exist (see Valid).
func ToGregorian(jy, jm, jd int) (gy, gm, gd int, err error) {
	if !Valid(jy, jm, jd) {
		return 0, 0, 0, fmt.Errorf("%w: %04d/%02d/%02d", ErrInvalidDate, jy, jm, jd)
	}
	gy, gm, gd = d2g(j2d(jy, jm, jd))
	return gy, gm, gd, nil
}

// FromGregorian converts a Gregorian date to a Jalali date. The input is not
// validated; out-of-range days roll over as in the underlying day count.
func FromGregorian(gy, gm, gd int) Date {
	jy, jm, jd := gregorianToJalali(gy, gm, gd)
	return Date{jy, jm, jd}
}

// Valid reports whether jy/jm/jd is a real Jalali date within the algorithm
// range (years -61..3177).
func Valid(jy, jm, jd int) bool {
	return jy >= -61 && jy <= 3177 && jm >= 1 && jm <= 12 && jd >= 1 && jd <= MonthLength(jy, jm)
}

// IsLeap reports whether jy is a Jalali leap year (Esfand has 30 days).
func IsLeap(jy int) bool {
	leap, _, _, err := jalCal(jy, false)
	return err == nil && leap == 0
}

// MonthLength returns the number of days in month jm of year jy, or 0 for an
// invalid month.
func MonthLength(jy, jm int) int {
	switch {
	case jm >= 1 && jm <= 6:
		return 31
	case jm >= 7 && jm <= 11:
		return 30
	case jm == 12:
		if IsLeap(jy) {
			return 30
		}
		return 29
	}
	return 0
}

// NormalizeDigits converts Persian and Arabic-Indic digits to ASCII and
// leaves every other rune unchanged.
func NormalizeDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, s)
}

// ---- jalaali-js port. div/mod truncate toward zero, matching Go's / and %.

var breaks = [...]int{-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210,
	1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178}

func jalCal(jy int, withoutLeap bool) (leap, gy, march int, err error) {
	bl := len(breaks)
	gy = jy + 621
	leapJ := -14
	jp := breaks[0]
	if jy < jp || jy >= breaks[bl-1] {
		return 0, 0, 0, fmt.Errorf("%w: year %d out of range", ErrInvalidDate, jy)
	}
	var jump int
	for i := 1; i < bl; i++ {
		jm := breaks[i]
		jump = jm - jp
		if jy < jm {
			break
		}
		leapJ += jump/33*8 + (jump%33)/4
		jp = jm
	}
	n := jy - jp
	leapJ += n/33*8 + (n%33+3)/4
	if jump%33 == 4 && jump-n == 4 {
		leapJ++
	}
	leapG := gy/4 - (gy/100+1)*3/4 - 150
	march = 20 + leapJ - leapG
	if withoutLeap {
		return 0, gy, march, nil
	}
	if jump-n < 6 {
		n = n - jump + (jump+4)/33*33
	}
	leap = ((n+1)%33 - 1) % 4
	if leap == -1 {
		leap = 4
	}
	return leap, gy, march, nil
}

func j2d(jy, jm, jd int) int {
	_, gy, march, _ := jalCal(jy, true)
	return g2d(gy, 3, march) + (jm-1)*31 - jm/7*(jm-7) + jd - 1
}

func gregorianToJalali(gy, gm, gd int) (int, int, int) {
	return d2j(g2d(gy, gm, gd))
}

func d2j(jdn int) (jy, jm, jd int) {
	gy, _, _ := d2g(jdn)
	jy = gy - 621
	leap, _, march, _ := jalCal(jy, false)
	jdn1f := g2d(gy, 3, march)
	k := jdn - jdn1f
	if k >= 0 {
		if k <= 185 {
			return jy, 1 + k/31, k%31 + 1
		}
		k -= 186
	} else {
		jy--
		k += 179
		if leap == 1 {
			k++
		}
	}
	return jy, 7 + k/30, k%30 + 1
}

func g2d(gy, gm, gd int) int {
	d := (gy+(gm-8)/6+100100)*1461/4 + (153*((gm+9)%12)+2)/5 + gd - 34840408
	return d - (gy+100100+(gm-8)/6)/100*3/4 + 752
}

func d2g(jdn int) (gy, gm, gd int) {
	j := 4*jdn + 139361631
	j += (4*jdn+183187720)/146097*3/4*4 - 3908
	i := (j%1461)/4*5 + 308
	gd = (i%153)/5 + 1
	gm = (i/153)%12 + 1
	gy = j/1461 - 100100 + (8-gm)/6
	return gy, gm, gd
}
