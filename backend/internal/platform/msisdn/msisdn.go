// Package msisdn normalizes Iranian phone numbers and guesses the home
// operator of mobile numbers from the prefix.
//
// Canonical form used across the system and with PishgamRayan:
// "98" + the 10-digit national significant number (NSN), e.g.
//
//	mobile   989121234567  (NSN starts with 9)
//	landline 983131234567  (NSN = 2-digit area code + 8-digit subscriber)
//
// SMS recipients must be mobile: use Normalize, which rejects landlines.
// Voice recipients (TTS, voice file, voice OTP) may also be landlines: use
// NormalizeDestination, which reports the kind. Adapters convert the
// canonical form to whatever their upstream expects (National gives the
// "0"-prefixed national form).
//
// Operator detection is BEST-EFFORT: Iran has mobile number portability
// (ترابرد), so the prefix shows the original operator, not necessarily the
// current one. Use it for routing hints and price estimates only; the
// prefix table below must be reviewed against CRA allocations periodically.
package msisdn

import (
	"errors"
	"strings"
	"unicode"
)

// Operator identifies an Iranian mobile network operator.
// Numeric values intentionally match PishgamRayan SmartSMS enums
// (1=MCI, 2=Irancell, 3=Rightel) but adapters must still map explicitly.
type Operator int8

// Known operators. OperatorUnknown is also used for landlines.
const (
	OperatorUnknown  Operator = 0
	OperatorMCI      Operator = 1 // همراه اول
	OperatorIrancell Operator = 2 // ایرانسل
	OperatorRightel  Operator = 3 // رایتل
	OperatorMVNO     Operator = 9 // اپراتورهای مجازی (شاتل موبایل، سامانتل، …)
)

// String returns a stable lowercase identifier.
func (o Operator) String() string {
	switch o {
	case OperatorMCI:
		return "mci"
	case OperatorIrancell:
		return "irancell"
	case OperatorRightel:
		return "rightel"
	case OperatorMVNO:
		return "mvno"
	default:
		return "unknown"
	}
}

// ParseOperator is the inverse of String.
func ParseOperator(s string) Operator {
	switch strings.ToLower(s) {
	case "mci":
		return OperatorMCI
	case "irancell":
		return OperatorIrancell
	case "rightel":
		return OperatorRightel
	case "mvno":
		return OperatorMVNO
	default:
		return OperatorUnknown
	}
}

// DestinationKind classifies a valid Iranian phone number.
type DestinationKind uint8

// Destination kinds. The zero value DestUnknown is returned together with
// an error and by KindOf for strings that are not canonical.
const (
	DestUnknown  DestinationKind = iota
	DestMobile                   // NSN starts with 9; may receive SMS and voice
	DestLandline                 // fixed line; may receive voice only
)

// String returns a stable lowercase identifier.
func (k DestinationKind) String() string {
	switch k {
	case DestMobile:
		return "mobile"
	case DestLandline:
		return "landline"
	default:
		return "unknown"
	}
}

// ErrInvalid is returned for input that is not a valid Iranian phone number
// of the requested kind. ErrLandline and ErrForeign are more specific causes;
// errors.Is(err, ErrInvalid) is true for both.
var ErrInvalid = errors.New("msisdn: not a valid Iranian phone number")

var (
	// ErrLandline is returned by Normalize for a valid Iranian landline
	// number, where an SMS-capable mobile number is required.
	ErrLandline error = &causeError{"msisdn: landline number where a mobile number is required"}
	// ErrForeign is returned when the input carries an explicit international
	// prefix ("+" or "00") with a country code other than 98.
	ErrForeign error = &causeError{"msisdn: non-Iranian international number"}
)

// causeError is a specific invalid-number cause that also matches ErrInvalid.
type causeError struct{ msg string }

func (e *causeError) Error() string { return e.msg }
func (e *causeError) Unwrap() error { return ErrInvalid }

// maxDigits is the longest digit string any accepted shape can have:
// "0098" + trunk "0" + 10-digit NSN.
const maxDigits = 15

// landlineAreas are the two-digit area codes (after the trunk 0) of the 31
// provinces. A landline NSN is an area code followed by 8 subscriber digits.
var landlineAreas = map[string]struct{}{
	"11": {}, // مازندران
	"13": {}, // گیلان
	"17": {}, // گلستان
	"21": {}, // تهران
	"23": {}, // سمنان
	"24": {}, // زنجان
	"25": {}, // قم
	"26": {}, // البرز
	"28": {}, // قزوین
	"31": {}, // اصفهان
	"34": {}, // کرمان
	"35": {}, // یزد
	"38": {}, // چهارمحال و بختیاری
	"41": {}, // آذربایجان شرقی
	"44": {}, // آذربایجان غربی
	"45": {}, // اردبیل
	"51": {}, // خراسان رضوی
	"54": {}, // سیستان و بلوچستان
	"56": {}, // خراسان جنوبی
	"58": {}, // خراسان شمالی
	"61": {}, // خوزستان
	"66": {}, // لرستان
	"71": {}, // فارس
	"74": {}, // کهگیلویه و بویراحمد
	"76": {}, // هرمزگان
	"77": {}, // بوشهر
	"81": {}, // همدان
	"83": {}, // کرمانشاه
	"84": {}, // ایلام
	"86": {}, // مرکزی
	"87": {}, // کردستان
}

// isSeparator reports whether r may appear between digits and is ignored:
// any white space (including NBSP, tab, CR/LF), any Unicode format character
// (BOM U+FEFF, ZWNJ/ZWJ, LRM/RLM, the bidi embeddings and isolates U+202A–
// U+202E and U+2066–U+2069, ALM U+061C, soft hyphen), dash punctuation
// ('-', '‐', '–', '—', …), '.', '(' and ')'. These are what copy/paste from
// phones, RTL web pages and Excel "CSV UTF-8" exports put around numbers.
func isSeparator(r rune) bool {
	switch r {
	case '.', '(', ')':
		return true
	}
	return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Pd, r)
}

// digitValue returns the ASCII digit for an ASCII, Persian (۰-۹) or
// Arabic-Indic (٠-٩) digit.
func digitValue(r rune) (byte, bool) {
	switch {
	case r >= '0' && r <= '9':
		return byte(r), true
	case r >= '۰' && r <= '۹':
		return byte('0' + (r - '۰')), true
	case r >= '٠' && r <= '٩':
		return byte('0' + (r - '٠')), true
	}
	return 0, false
}

// parse extracts the 10-digit NSN from in. prefixed reports whether the
// input carried a trunk 0 or a country code (bare NSNs are only accepted for
// mobiles, see classify).
func parse(in string) (nsn string, prefixed bool, err error) {
	var buf [maxDigits]byte
	n := 0
	plus := false
	for _, r := range in {
		if c, ok := digitValue(r); ok {
			if n == maxDigits {
				return "", false, ErrInvalid
			}
			buf[n] = c
			n++
			continue
		}
		switch {
		case r == '+' && !plus && n == 0:
			plus = true // only once, before any digit
		case isSeparator(r):
		default:
			return "", false, ErrInvalid
		}
	}
	d := string(buf[:n])
	switch {
	case plus:
		switch {
		case strings.HasPrefix(d, "98"):
			d, prefixed = d[2:], true
		case d == "" || d[0] == '0':
			return "", false, ErrInvalid // no country code starts with 0
		default:
			return "", false, ErrForeign
		}
	case strings.HasPrefix(d, "00"):
		switch {
		case strings.HasPrefix(d, "0098"):
			d, prefixed = d[4:], true
		case len(d) > 2 && d[2] != '0':
			return "", false, ErrForeign
		default:
			return "", false, ErrInvalid
		}
	case strings.HasPrefix(d, "98") && (len(d) == 12 || len(d) == 13):
		d, prefixed = d[2:], true
	}
	// Trunk 0, alone ("0912…") or after the country code ("+98 (0) 912…").
	if len(d) == 11 && d[0] == '0' {
		d, prefixed = d[1:], true
	}
	if len(d) != 10 {
		return "", false, ErrInvalid
	}
	return d, prefixed, nil
}

// classify returns the kind of a 10-digit NSN. Landlines must have come
// with a trunk 0 or country code: a bare 10-digit number starting 1–8 is
// more likely a national ID or a typo than a phone number.
func classify(nsn string, prefixed bool) DestinationKind {
	if len(nsn) != 10 {
		return DestUnknown
	}
	for i := 0; i < len(nsn); i++ {
		if nsn[i] < '0' || nsn[i] > '9' {
			return DestUnknown
		}
	}
	switch {
	case nsn[0] == '9':
		return DestMobile
	case prefixed:
		if _, ok := landlineAreas[nsn[:2]]; ok {
			return DestLandline
		}
	}
	return DestUnknown
}

// NormalizeDestination converts a mobile or landline number to the canonical
// "98" + NSN form and reports its kind. Use it where landlines are allowed
// (voice); SMS paths use Normalize.
//
// It accepts every input shape Normalize accepts. Landlines must carry the
// trunk 0 or the country code ("02112345678", "021-1234 5678",
// "+98 21 1234 5678", "00982112345678", "982112345678"); the area code must
// be one of the 31 provincial codes and the subscriber number 8 digits.
// Canonical landline example: "03131234567" -> "983131234567".
//
// Errors: ErrForeign for a non-98 international number, otherwise
// ErrInvalid. The kind is DestUnknown whenever err != nil.
func NormalizeDestination(in string) (canonical string, kind DestinationKind, err error) {
	nsn, prefixed, err := parse(in)
	if err != nil {
		return "", DestUnknown, err
	}
	kind = classify(nsn, prefixed)
	if kind == DestUnknown {
		return "", DestUnknown, ErrInvalid
	}
	return "98" + nsn, kind, nil
}

// Normalize converts an Iranian mobile number to "989XXXXXXXXX".
//
// Accepted shapes: 09121234567, 9121234567, 989121234567, +989121234567,
// 00989121234567, and the "+98 with trunk 0" forms +98 (0) 912…,
// +98-0912-…, 0098 0912…. Digits may be ASCII, Persian or Arabic-Indic.
// Separators anywhere are ignored: white space (incl. NBSP, tab, CR),
// dashes, '.', '(', ')', and invisible format characters (BOM, ZWNJ, LRM/RLM
// and other bidi controls added by copy/paste from phones and RTL pages).
//
// '+' may appear once, before the first digit, and must then be followed by
// country code 98; "+960 7123456" and "+9121234567" (+91) are foreign
// (ErrForeign), never reinterpreted as Iranian national numbers. A valid
// landline returns ErrLandline; anything else ErrInvalid.
func Normalize(in string) (string, error) {
	canonical, kind, err := NormalizeDestination(in)
	switch {
	case err != nil:
		return "", err
	case kind == DestLandline:
		return "", ErrLandline
	}
	return canonical, nil
}

// MustNormalize is Normalize for tests and constants; it panics on error.
func MustNormalize(in string) string {
	n, err := Normalize(in)
	if err != nil {
		panic(err)
	}
	return n
}

// IsCanonical reports whether s is already a canonical mobile number
// ("989XXXXXXXXX"). Landlines are not canonical mobiles; see KindOf.
func IsCanonical(s string) bool { return KindOf(s) == DestMobile }

// KindOf returns the kind of a canonical number ("98" + NSN), or DestUnknown
// when s is not canonical. It does not normalize its input.
func KindOf(canonical string) DestinationKind {
	if len(canonical) != 12 || !strings.HasPrefix(canonical, "98") {
		return DestUnknown
	}
	return classify(canonical[2:], true)
}

// National returns the "0"-prefixed national form of a canonical mobile or
// landline number ("989121234567" -> "09121234567", "983131234567" ->
// "03131234567"). Any other input is returned unchanged.
func National(canonical string) string {
	if KindOf(canonical) == DestUnknown {
		return canonical
	}
	return "0" + canonical[2:]
}

// prefixes maps the first digits after "98" (i.e. "9XX" or "9XXX") to the
// original operator. Longest match wins.
//
// TODO(core): verify against the current CRA numbering plan before using
// for anything stronger than hints.
var prefixes = map[string]Operator{
	// MCI / همراه اول
	"910": OperatorMCI, "911": OperatorMCI, "912": OperatorMCI, "913": OperatorMCI,
	"914": OperatorMCI, "915": OperatorMCI, "916": OperatorMCI, "917": OperatorMCI,
	"918": OperatorMCI, "919": OperatorMCI, "990": OperatorMCI, "991": OperatorMCI,
	"992": OperatorMCI, "993": OperatorMCI, "994": OperatorMCI,
	// Irancell / ایرانسل
	"930": OperatorIrancell, "933": OperatorIrancell, "935": OperatorIrancell,
	"936": OperatorIrancell, "937": OperatorIrancell, "938": OperatorIrancell,
	"939": OperatorIrancell, "900": OperatorIrancell, "901": OperatorIrancell,
	"902": OperatorIrancell, "903": OperatorIrancell, "904": OperatorIrancell,
	"905": OperatorIrancell, "941": OperatorIrancell,
	// Rightel / رایتل
	"920": OperatorRightel, "921": OperatorRightel, "922": OperatorRightel, "923": OperatorRightel,
	// MVNOs (Shatel Mobile 998, others under 999)
	"998": OperatorMVNO, "999": OperatorMVNO,
}

// OperatorOf returns the original operator for a canonical mobile number,
// and OperatorUnknown for landlines and non-canonical input.
func OperatorOf(canonical string) Operator {
	if !IsCanonical(canonical) {
		return OperatorUnknown
	}
	nsn := canonical[2:] // "9121234567"
	for l := 4; l >= 3; l-- {
		if op, ok := prefixes[nsn[:l]]; ok {
			return op
		}
	}
	return OperatorUnknown
}
