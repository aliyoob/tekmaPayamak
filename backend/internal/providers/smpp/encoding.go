package smpp

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"tekmapayamak/internal/platform/smsparts"
)

// SMPP data_coding values we send and decode.
const (
	codingDefault = 0x00 // SMSC default alphabet: GSM 03.38, one septet per octet (unpacked)
	codingASCII   = 0x01 // IA5 / ASCII
	codingLatin1  = 0x03 // ISO-8859-1
	codingUCS2    = 0x08 // UCS-2 / UTF-16BE
)

// gsm7Basic is the GSM 03.38 default alphabet in code order (0x00..0x7F);
// 0x1B is the escape to the extension table. It is the same character set
// platform/smsparts counts as one septet, so a body smsparts.Detect calls
// GSM7 always encodes.
const gsm7Basic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
	"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"

// gsm7Ext is the GSM 03.38 extension table (sent as 0x1B + code).
var gsm7Ext = map[rune]byte{
	'\f': 0x0A, '^': 0x14, '{': 0x28, '}': 0x29, '\\': 0x2F,
	'[': 0x3C, '~': 0x3D, ']': 0x3E, '|': 0x40, '€': 0x65,
}

var (
	gsm7Encode = map[rune]byte{}
	gsm7Decode [128]rune
	gsm7ExtDec = map[byte]rune{}
)

func init() {
	i := 0
	for _, r := range gsm7Basic {
		gsm7Decode[i] = r
		if r != 0x1b {
			gsm7Encode[r] = byte(i)
		}
		i++
	}
	if i != 128 {
		panic(fmt.Sprintf("smpp: GSM 03.38 table has %d entries", i))
	}
	for r, b := range gsm7Ext {
		gsm7ExtDec[b] = r
	}
}

// encodeGSM7 returns s in the GSM 03.38 default alphabet, one septet per
// octet (SMPP data_coding 0, unpacked). It fails on a character outside
// the alphabet and its extension table.
func encodeGSM7(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if b, ok := gsm7Encode[r]; ok {
			out = append(out, b)
			continue
		}
		if b, ok := gsm7Ext[r]; ok {
			out = append(out, 0x1b, b)
			continue
		}
		return nil, fmt.Errorf("smpp: character %U is not in the GSM 03.38 alphabet", r)
	}
	return out, nil
}

// decodeGSM7 decodes unpacked GSM 03.38 septets. Unknown escapes decode to
// the basic-table character, as 3GPP TS 23.038 recommends.
func decodeGSM7(b []byte) string {
	var sb strings.Builder
	for i := 0; i < len(b); i++ {
		c := b[i] & 0x7f
		if c == 0x1b && i+1 < len(b) {
			i++
			if r, ok := gsm7ExtDec[b[i]&0x7f]; ok {
				sb.WriteRune(r)
			} else {
				sb.WriteRune(gsm7Decode[b[i]&0x7f])
			}
			continue
		}
		sb.WriteRune(gsm7Decode[c])
	}
	return sb.String()
}

// encodeUCS2 returns s as UTF-16BE (surrogate pairs kept), SMPP
// data_coding 8.
func encodeUCS2(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 2*len(units))
	for i, u := range units {
		out[2*i] = byte(u >> 8)
		out[2*i+1] = byte(u)
	}
	return out
}

// decodeUCS2 decodes UTF-16BE; a trailing odd byte is dropped.
func decodeUCS2(b []byte) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(units))
}

// decodeText decodes short_message / message_payload bytes by data_coding.
// Codings we do not know (binary, national) are decoded as Latin-1 so the
// text is never lost; the caller keeps the raw coding for audit.
func decodeText(coding byte, b []byte) string {
	switch {
	case coding == codingDefault:
		return decodeGSM7(b)
	case coding == codingUCS2:
		return decodeUCS2(b)
	case coding == codingASCII:
		return string(b)
	case coding&0xF0 == 0xF0: // GSM message class coding group
		if coding&0x04 != 0 {
			return latin1(b)
		}
		return decodeGSM7(b)
	case coding&0xC0 == 0x00 && coding&0x0C == 0x08: // general data coding group, UCS2
		return decodeUCS2(b)
	}
	return latin1(b)
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// encodeBody returns the wire bytes and data_coding of one text part. GSM7
// bodies use data_coding 0 (unpacked), everything else UCS-2 (data_coding
// 8); the encoding is derived from the text actually sent (smsparts).
func encodeBody(enc smsparts.Encoding, s string) ([]byte, byte, error) {
	if enc == smsparts.GSM7 {
		b, err := encodeGSM7(s)
		return b, codingDefault, err
	}
	return encodeUCS2(s), codingUCS2, nil
}

// splitBody cuts body into the parts sent for concatMode, returning the
// encoding of the whole body. udh8, sar and payload use smsparts.Split, so
// the part count equals what the core priced (smsparts.Count). udh16
// carries a one-octet longer header, so its parts hold one unit less (152
// GSM-7 septets / 66 UCS-2 units) and a body near a part boundary may need
// one more segment than priced (recorded in docs/handoff/smpp.md). payload
// sends the whole body in one PDU.
func splitBody(body, concatMode string) (smsparts.Encoding, []string) {
	switch concatMode {
	case ConcatPayload:
		enc := smsparts.Detect(body)
		if body == "" {
			return enc, nil
		}
		return enc, []string{body}
	case ConcatUDH16:
		return splitWith(body, 152, 66)
	}
	return smsparts.Split(body)
}

// splitWith is smsparts.Split with other per-part sizes for concatenated
// messages (the single-part limits are unchanged).
func splitWith(body string, gsmMulti, ucsMulti int) (smsparts.Encoding, []string) {
	enc := smsparts.Detect(body)
	if body == "" {
		return enc, nil
	}
	single, multi := smsparts.GSM7Single, gsmMulti
	cost := gsmCost
	if enc == smsparts.UCS2 {
		single, multi, cost = smsparts.UCS2Single, ucsMulti, utf16Cost
	}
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

func gsmCost(r rune) int {
	if _, ok := gsm7Ext[r]; ok {
		return 2
	}
	return 1
}

func utf16Cost(r rune) int {
	if n := utf16.RuneLen(r); n > 0 {
		return n
	}
	return 1
}
