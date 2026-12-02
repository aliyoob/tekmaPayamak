package messaging

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
)

// Rejection reasons of a recipient at intake (RejectedRecipient.reason in
// the Public API).
const (
	ReasonInvalidNumber = "invalid_number"
	ReasonDuplicate     = "duplicate"
	ReasonBlacklisted   = "blacklisted"
	ReasonOptedOut      = "opted_out"
)

// Intake limits.
const (
	MaxRecipients    = 5000 // per sms/otp request
	MaxP2PMessages   = 1000 // per p2p request
	MaxClientRef     = 64
	MaxScheduleAhead = 90 // days
)

// recipient is one accepted destination at intake.
type recipient struct {
	index    int // position in the request
	msisdn   string
	operator msisdn.Operator
	body     string // P2P only
}

// normalizeRecipients canonicalizes raw numbers. Invalid numbers are
// rejected; with dedupe, a repeated number keeps its first occurrence.
func normalizeRecipients(raw []string, bodies []string, dedupe bool) ([]recipient, []Rejection) {
	var (
		out  []recipient
		rejs []Rejection
		seen = map[string]bool{}
	)
	for i, r := range raw {
		c, err := msisdn.Normalize(r)
		if err != nil {
			rejs = append(rejs, Rejection{Index: i, Recipient: r, Reason: ReasonInvalidNumber})
			continue
		}
		if dedupe && seen[c] {
			rejs = append(rejs, Rejection{Index: i, Recipient: c, Reason: ReasonDuplicate})
			continue
		}
		seen[c] = true
		rc := recipient{index: i, msisdn: c, operator: msisdn.OperatorOf(c)}
		if bodies != nil {
			rc.body = bodies[i]
		}
		out = append(out, rc)
	}
	return out, rejs
}

// placeholderRE matches template placeholders {0}, {1}, …
var placeholderRE = regexp.MustCompile(`\{(\d+)\}`)

// renderTemplate substitutes params into body's positional placeholders.
// Placeholders without a param are left as is (CheckParams rejects a
// param count mismatch before this runs).
func renderTemplate(body string, params []string) string {
	return placeholderRE.ReplaceAllStringFunc(body, func(m string) string {
		n, err := strconv.Atoi(m[1 : len(m)-1])
		if err != nil || n < 0 || n >= len(params) {
			return m
		}
		return params[n]
	})
}

// linkRE detects URLs and bare domains (advertising link rule).
var linkRE = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9][a-z0-9-]*\.(ir|com|net|org|info|io|co|me|xyz|link|site|app|online|shop|store|biz|tk|ly|gl|to)\b)`)

// containsLink reports whether body contains a URL or a domain name.
func containsLink(body string) bool { return linkRE.MatchString(normalizeText(body)) }

// normalizeText prepares text for keyword matching: Persian digits to
// ASCII, Arabic yeh/kaf to Persian, ZWNJ/tatweel removed, lower case.
func normalizeText(s string) string {
	s = jalali.NormalizeDigits(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case 'ي', 'ى':
			r = 'ی'
		case 'ك':
			r = 'ک'
		case '‌', '‍', 'ـ':
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// ContentRule is an admin rule on message text.
type ContentRule struct {
	ID      string
	Name    string
	Pattern string
	Match   string // keyword | regex
	Action  string // block | review
	Scope   string // all | advertising
	Enabled bool
}

// Content rule enums.
const (
	MatchKeyword  = "keyword"
	MatchRegex    = "regex"
	ActionBlock   = "block"
	ActionReview  = "review"
	ScopeAll      = "all"
	ScopeAdvert   = "advertising"
	maxRegexInput = 4000
)

// ErrInvalidContentRule wraps content rule validation failures; the error
// is a *ContentRuleError naming the field.
var ErrInvalidContentRule = errors.New("messaging: invalid content rule")

// ContentRuleError is a content rule validation failure on one field of
// the admin request body (name, pattern, match, action, scope).
type ContentRuleError struct {
	Field, Code, Message string
}

func (e *ContentRuleError) Error() string {
	return "messaging: invalid content rule: " + e.Field + ": " + e.Message
}

// Unwrap makes errors.Is(err, ErrInvalidContentRule) hold.
func (e *ContentRuleError) Unwrap() error { return ErrInvalidContentRule }

func validateContentRule(r ContentRule) error {
	bad := func(field, code, msg string) error { return &ContentRuleError{Field: field, Code: code, Message: msg} }
	switch {
	case strings.TrimSpace(r.Name) == "" || len(r.Name) > 200:
		return bad("name", "invalid_length", "name must be 1..200 characters")
	case strings.TrimSpace(r.Pattern) == "" || len(r.Pattern) > 500:
		return bad("pattern", "invalid_length", "pattern must be 1..500 characters")
	case r.Match != MatchKeyword && r.Match != MatchRegex:
		return bad("match", "invalid_value", "match must be keyword or regex")
	case r.Action != ActionBlock && r.Action != ActionReview:
		return bad("action", "invalid_value", "action must be block or review")
	case r.Scope != ScopeAll && r.Scope != ScopeAdvert:
		return bad("scope", "invalid_value", "scope must be all or advertising")
	}
	if r.Match == MatchRegex {
		if _, err := regexp.Compile("(?i)" + r.Pattern); err != nil {
			return bad("pattern", "invalid_regex", "pattern is not a valid regular expression")
		}
	}
	return nil
}

// matches reports whether r applies to body (already normalized) on a
// line of the given advertising-ness.
func (r ContentRule) matches(normBody string, advertising bool) bool {
	if !r.Enabled || (r.Scope == ScopeAdvert && !advertising) {
		return false
	}
	switch r.Match {
	case MatchKeyword:
		return strings.Contains(normBody, normalizeText(r.Pattern))
	case MatchRegex:
		re, err := regexp.Compile("(?i)" + r.Pattern)
		if err != nil {
			return false
		}
		if len(normBody) > maxRegexInput {
			normBody = normBody[:maxRegexInput]
		}
		return re.MatchString(normBody)
	}
	return false
}

// contentVerdict evaluates rules against bodies: blocked names the first
// blocking rule, flagged is true when a review rule matched.
func contentVerdict(rules []ContentRule, bodies []string, advertising bool) (blocked string, flagged bool) {
	for _, body := range bodies {
		nb := normalizeText(body)
		for _, r := range rules {
			if !r.matches(nb, advertising) {
				continue
			}
			if r.Action == ActionBlock {
				return r.Name, flagged
			}
			flagged = true
		}
	}
	return "", flagged
}

// IsOptOutKeyword reports whether an MO text is the Persian opt-out
// command «لغو11» (in any digit script, spacing or case), or the English
// STOP.
func IsOptOutKeyword(text string) bool {
	t := normalizeText(text)
	var b strings.Builder
	for _, r := range t {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		b.WriteRune(r)
	}
	switch b.String() {
	case "لغو11", "11لغو", "stop":
		return true
	}
	return false
}
