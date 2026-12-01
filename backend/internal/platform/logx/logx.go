// Package logx configures structured logging (log/slog) and provides
// helpers for keeping personal data out of logs.
package logx

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"unicode"
)

// New returns a slog.Logger writing to stdout in the requested format.
func New(level, format string) *slog.Logger {
	return NewWithWriter(os.Stdout, level, format)
}

// NewWithWriter is New with an explicit writer (useful in tests).
func NewWithWriter(w io.Writer, level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: parseLevel(level)}
	var h slog.Handler
	if strings.EqualFold(format, "text") {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	return slog.New(h)
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// MaskMSISDN hides enough digits of a phone number that logs never carry a
// full subscriber number, while keeping the prefix (country, operator or area
// code) and the last digits for debugging.
//
// Only digits (ASCII, Persian, Arabic-Indic) are counted and replaced; '+',
// separators and other runes keep their place. With D digits:
//
//	D < 8        every rune is masked             "1234567"          -> "*******"
//	D = 8..9     4 digits hidden, last 2 kept      "22334455"         -> "22****55"
//	D = 10..14   4 digits hidden, last 3 kept      "989121234567"     -> "98912****567"
//	D >= 15      all but first 3 and last 2 hidden (not a single number)
//
// For D = 10..14 the hidden digits are always the 4 before the last 3, so
// every shape of one number hides the same subscriber digits:
// "09121234567" -> "0912****567", "+98 912 123 4567" -> "+98 912 *** *567".
func MaskMSISDN(n string) string {
	r := []rune(n)
	digits := 0
	for _, c := range r {
		if unicode.IsDigit(c) {
			digits++
		}
	}
	var head, tail int
	switch {
	case digits < 8:
		return strings.Repeat("*", len(r))
	case digits <= 9:
		head, tail = digits-6, 2
	case digits <= 14:
		head, tail = digits-7, 3
	default:
		head, tail = 3, 2
	}
	i := 0
	for k, c := range r {
		if !unicode.IsDigit(c) {
			continue
		}
		if i >= head && i < digits-tail {
			r[k] = '*'
		}
		i++
	}
	return string(r)
}

// MSISDN returns a slog attribute with the phone number masked by MaskMSISDN.
func MSISDN(key, n string) slog.Attr { return slog.String(key, MaskMSISDN(n)) }
