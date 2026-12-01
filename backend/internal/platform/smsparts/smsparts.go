// Package smsparts detects SMS encoding and counts/splits message parts.
//
// Rules (3GPP TS 23.038 / 23.040):
//   - GSM-7 (default alphabet + extension table): 160 septets single part,
//     153 per part when concatenated. Extension characters cost 2 septets
//     and an escape pair is never split across parts.
//   - UCS-2: 70 UTF-16 units single part, 67 per part when concatenated.
//     A surrogate pair (e.g. emoji) is never split across parts.
//
// Any Persian/Arabic character forces UCS-2. Pricing uses this package's
// count; provider-side counts are reconciled separately.
//
// Count and Split are pure and unbounded (previews, reconciliation of long
// provider texts). Every intake path that will send a body — public API,
// resolved templates, bulk imports — must call Validate before quoting or
// holding credit, so oversized bodies are rejected once, consistently,
// before billing.
package smsparts

import (
	"errors"
	"fmt"
	"unicode/utf16"
)

// Encoding of an SMS body.
type Encoding uint8

// Encodings. The numeric values are stored; do not reorder.
const (
	GSM7 Encoding = iota // GSM 03.38 default alphabet + extension table
	UCS2                 // UTF-16 (UCS-2 with surrogate pairs)
)

// String returns "gsm7" or "ucs2".
func (e Encoding) String() string {
	if e == UCS2 {
		return "ucs2"
	}
	return "gsm7"
}

// Limits per encoding.
const (
	GSM7Single = 160 // septets in a single-part GSM-7 message
	GSM7Multi  = 153 // septets per part of a concatenated GSM-7 message
	UCS2Single = 70  // UTF-16 units in a single-part UCS-2 message
	UCS2Multi  = 67  // UTF-16 units per part of a concatenated UCS-2 message

	// MaxPartsCap is the protocol ceiling of a concatenated SMS: the 8-bit
	// concatenation UDH carries the part count in one octet. Count and Split
	// do not enforce it; callers must, normally through Validate (MaxParts is
	// lower).
	MaxPartsCap = 255

	// MaxParts is the product limit on parts per message (670 Persian or
	// 1530 GSM-7 characters), enforced by Validate at intake. It keeps every
	// body sendable: PishgamRayan allows recipients × parts ≤ 100 per request,
	// so a single recipient must never exceed that, and operators deliver long
	// concatenations unreliably. Raising it requires checking every provider's
	// MaxRecipientParts and the admin UI hint.
	MaxParts = 10
)

var (
	// ErrEmpty is returned by Validate for an empty body.
	ErrEmpty = errors.New("smsparts: empty message body")
	// ErrTooLong is returned (wrapped, with the counts) by Validate when a
	// body needs more than MaxParts parts.
	ErrTooLong = errors.New("smsparts: message body too long")
)

// Info describes how a body will be sent.
type Info struct {
	Encoding Encoding
	Units    int // septets for GSM7, UTF-16 code units for UCS2
	Parts    int // 0 for an empty body
}

// gsmBasic is the GSM 03.38 default alphabet (1 septet each).
var gsmBasic = func() map[rune]struct{} {
	const chars = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	m := make(map[rune]struct{}, len(chars))
	for _, r := range chars {
		m[r] = struct{}{}
	}
	return m
}()

// gsmExt is the GSM 03.38 extension table (escape + char = 2 septets).
var gsmExt = map[rune]struct{}{
	'\f': {}, '^': {}, '{': {}, '}': {}, '\\': {}, '[': {}, '~': {}, ']': {}, '|': {}, '€': {},
}

// septets returns the septet cost of r in GSM-7, or 0 if not representable.
func septets(r rune) int {
	if _, ok := gsmBasic[r]; ok {
		return 1
	}
	if _, ok := gsmExt[r]; ok {
		return 2
	}
	return 0
}

// utf16Units returns the UTF-16 cost of r (2 for a surrogate pair).
func utf16Units(r rune) int {
	if n := utf16.RuneLen(r); n > 0 {
		return n
	}
	return 1 // unreachable for runes decoded from a string (invalid -> U+FFFD)
}

// Detect returns GSM7 if every rune is representable in GSM-7, else UCS2.
func Detect(body string) Encoding {
	for _, r := range body {
		if septets(r) == 0 {
			return UCS2
		}
	}
	return GSM7
}

// limits returns the per-encoding sizes and the unit cost function.
func limits(enc Encoding) (single, multi int, cost func(rune) int) {
	if enc == UCS2 {
		return UCS2Single, UCS2Multi, utf16Units
	}
	return GSM7Single, GSM7Multi, septets
}

// Count returns encoding, unit count and number of parts for body. It does
// not enforce any limit (see Validate) and does not allocate.
func Count(body string) Info {
	enc := Detect(body)
	if body == "" {
		return Info{Encoding: enc}
	}
	single, multi, cost := limits(enc)
	units, parts, used := 0, 1, 0
	for _, r := range body {
		c := cost(r)
		units += c
		if used+c > multi {
			parts++
			used = 0
		}
		used += c
	}
	if units <= single {
		parts = 1
	}
	return Info{Encoding: enc, Units: units, Parts: parts}
}

// Validate counts body and enforces the product limits. It returns ErrEmpty
// for an empty body and an error wrapping ErrTooLong when the body needs
// more than MaxParts parts; Info is filled in either case.
func Validate(body string) (Info, error) {
	info := Count(body)
	switch {
	case info.Parts == 0:
		return info, ErrEmpty
	case info.Parts > MaxParts:
		return info, fmt.Errorf("%w: %d %s parts, max %d", ErrTooLong, info.Parts, info.Encoding, MaxParts)
	}
	return info, nil
}

// Split returns the body cut into the exact per-part strings a gateway
// would send (used by the SMPP connector for UDH concatenation). The parts
// concatenate back to body and len(parts) == Count(body).Parts. Like Count
// it enforces no limit: call Validate first and never send more than
// MaxPartsCap parts.
func Split(body string) (Encoding, []string) {
	enc := Detect(body)
	if body == "" {
		return enc, nil
	}
	single, multi, cost := limits(enc)
	total := 0
	for _, r := range body {
		total += cost(r)
	}
	if total <= single {
		return enc, []string{body}
	}
	var parts []string
	start, used := 0, 0
	for i, r := range body {
		c := cost(r)
		if used+c > multi {
			parts = append(parts, body[start:i])
			start, used = i, 0
		}
		used += c
	}
	return enc, append(parts, body[start:])
}
