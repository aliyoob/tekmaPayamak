package pishgamrayan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/providers"
)

// Codes of errors this package builds without a provider statusCode.
const (
	// CodeNoToken: the account has no token (Account.Secret is empty); no
	// request is sent. Classified like statusCode 33 (TokenIsNull).
	CodeNoToken = codePrefix + "no_token"
	// CodeTransport: the HTTP exchange failed (connection refused, reset,
	// TLS, timeout). Transient when the request never left, ambiguous for a
	// mutating call once it was written.
	CodeTransport = codePrefix + "transport"
	// CodeTimeout: like CodeTransport, for a context deadline or client
	// timeout.
	CodeTimeout = codePrefix + "timeout"
	// CodeBadResponse: the response could not be decoded or lacks its
	// statusCode. Ambiguous for a mutating call (it reached the provider),
	// transient for a read.
	CodeBadResponse = codePrefix + "bad_response"
	// CodeInvalidInput: the recipient was listed in the provider's
	// invalidInputs (wrong number, filtered text or link).
	CodeInvalidInput = codePrefix + "invalid_input"
	// CodeBadTemplateRef: SubmitRequest.TemplateRef is not a numeric otpId.
	CodeBadTemplateRef = codePrefix + "template_ref"
	// CodeBadRequest: this adapter refused the request before sending it
	// (a check the provider would fail with a permanent code).
	CodeBadRequest = codePrefix + "bad_request"
)

// StatusError is the cause (providers.Error.Err) of every error this
// package derives from a provider response. Use StatusOf to read the raw
// statusCode, e.g. in the SmartSMS module.
type StatusError struct {
	Endpoint   string // method name, e.g. "Send"
	HTTPStatus int    // 0 when no response was received
	// Code is the response's statusCode; HasCode is false when the body
	// had none (HTTP-level failure, undecodable body).
	Code    StatusCode
	HasCode bool
	// ProviderMessage is the body's message / errorMessage, with long digit
	// runs (phone numbers) masked.
	ProviderMessage string
	// ValidationErrors lists the body's validationErrors / errors (code 61),
	// masked like ProviderMessage.
	ValidationErrors []string
}

func (e *StatusError) Error() string {
	var b strings.Builder
	b.WriteString("pishgamrayan ")
	b.WriteString(e.Endpoint)
	if e.HTTPStatus != 0 {
		fmt.Fprintf(&b, ": HTTP %d", e.HTTPStatus)
	}
	if e.HasCode {
		fmt.Fprintf(&b, ": statusCode %d", e.Code)
	}
	if e.ProviderMessage != "" {
		b.WriteString(": ")
		b.WriteString(e.ProviderMessage)
	}
	if len(e.ValidationErrors) > 0 {
		b.WriteString(": ")
		b.WriteString(strings.Join(e.ValidationErrors, "; "))
	}
	return b.String()
}

// StatusOf returns the PishgamRayan statusCode behind err, if err came from
// a response that carried one.
func StatusOf(err error) (StatusCode, bool) {
	var se *StatusError
	if errors.As(err, &se) && se.HasCode {
		return se.Code, true
	}
	return 0, false
}

// ValidationErrorsOf returns the validation errors (statusCode 61) behind
// err, if any.
func ValidationErrorsOf(err error) []string {
	var se *StatusError
	if errors.As(err, &se) {
		return se.ValidationErrors
	}
	return nil
}

// errorProbe reads the fields every PishgamRayan error body may carry.
type errorProbe struct {
	StatusCode       *StatusCode     `json:"statusCode"`
	Message          *string         `json:"message"`
	ErrorMessage     *string         `json:"errorMessage"`
	ValidationErrors json.RawMessage `json:"validationErrors"`
	Errors           json.RawMessage `json:"errors"` // ASP.NET model validation problem
	Title            string          `json:"title"`
}

func (p errorProbe) providerMessage() string {
	switch {
	case p.ErrorMessage != nil && *p.ErrorMessage != "":
		return sanitize(*p.ErrorMessage)
	case p.Message != nil && *p.Message != "":
		return sanitize(*p.Message)
	}
	return sanitize(p.Title)
}

func (p errorProbe) validationErrors() []string {
	out := flattenErrors(p.ValidationErrors)
	return append(out, flattenErrors(p.Errors)...)
}

// flattenErrors renders a validation error list that may be an array of
// strings, an object of field → messages (ASP.NET) or a string.
func flattenErrors(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		for i := range list {
			list[i] = sanitize(list[i])
		}
		return list
	}
	var byField map[string][]string
	if json.Unmarshal(raw, &byField) == nil {
		var out []string
		for f, msgs := range byField {
			for _, m := range msgs {
				out = append(out, sanitize(f+": "+m))
			}
		}
		return out
	}
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{sanitize(one)}
	}
	return []string{sanitize(string(raw))}
}

var digitRun = regexp.MustCompile(`[0-9۰-۹٠-٩]{8,}`)

// sanitize masks phone-number-like digit runs (providers.Error.Message must
// never hold a full phone number) and bounds the length.
func sanitize(s string) string {
	s = digitRun.ReplaceAllStringFunc(strings.TrimSpace(s), logx.MaskMSISDN)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// codeError builds the classified error for a statusCode answer.
func codeError(ep endpoint, httpStatus int, c StatusCode, p errorProbe) *providers.Error {
	pe := classify(ep, c)
	if pe == nil {
		return nil
	}
	se := &StatusError{
		Endpoint: ep.name, HTTPStatus: httpStatus, Code: c, HasCode: true,
		ProviderMessage: p.providerMessage(), ValidationErrors: p.validationErrors(),
	}
	if len(se.ValidationErrors) > 0 {
		pe.Message += ": " + strings.Join(se.ValidationErrors, "; ")
	}
	pe.Err = se
	return pe
}

// httpError classifies a response without a statusCode by its HTTP status.
func httpError(ep endpoint, resp *http.Response, p errorProbe) *providers.Error {
	st := resp.StatusCode
	se := &StatusError{Endpoint: ep.name, HTTPStatus: st, ProviderMessage: p.providerMessage(), ValidationErrors: p.validationErrors()}
	pe := &providers.Error{Code: codePrefix + "http_" + strconv.Itoa(st), Err: se, Scope: providers.ScopeAccount}
	switch {
	case st >= 200 && st < 300:
		return badResponse(ep, st, errors.New("response without statusCode"))
	case st == http.StatusTooManyRequests:
		pe.Class = providers.ClassRateLimited
		pe.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), time.Now())
		pe.Message = "rate limited by provider"
	case st == http.StatusUnauthorized || st == http.StatusForbidden:
		pe.Class = providers.ClassAccountBlocked
		pe.Message = "provider refused the credentials (token or IP)"
	case st == http.StatusNotFound || st == http.StatusMethodNotAllowed:
		// The method does not exist at this base URL: wrong baseUrl or API
		// version. A configuration problem of the account.
		pe.Class = providers.ClassAccountBlocked
		pe.Message = "provider endpoint not found (check baseUrl)"
	case st == http.StatusRequestTimeout:
		pe.Class = providers.ClassTransient
		pe.Message = "provider timed out reading the request"
	case st == http.StatusBadGateway || st == http.StatusServiceUnavailable:
		// A proxy or the server refused before processing.
		pe.Class = providers.ClassTransient
		pe.Message = "provider unavailable"
	case st >= 500:
		// 500/504 and friends: the request may have been processed.
		pe.Class = providers.ClassTransient
		if ep.mutating {
			pe.Class = providers.ClassAmbiguous
		}
		pe.Message = "provider server error"
	default:
		// 400 and other 4xx: the server refused the request as malformed
		// before running the method (our bug).
		pe.Class = providers.ClassPermanent
		pe.Scope = providers.ScopeRequest
		pe.Message = "provider rejected the request"
	}
	if len(se.ValidationErrors) > 0 {
		pe.Message += ": " + strings.Join(se.ValidationErrors, "; ")
	} else if se.ProviderMessage != "" {
		pe.Message += ": " + se.ProviderMessage
	}
	return pe
}

// badResponse is a response that reached us but cannot be understood.
func badResponse(ep endpoint, httpStatus int, cause error) *providers.Error {
	class := providers.ClassTransient
	if ep.mutating {
		class = providers.ClassAmbiguous
	}
	return &providers.Error{
		Class: class, Scope: providers.ScopeAccount, Code: CodeBadResponse,
		Message: "undecodable " + ep.name + " response",
		Err:     fmt.Errorf("%w: %w", &StatusError{Endpoint: ep.name, HTTPStatus: httpStatus}, cause),
	}
}

// transportError classifies a failed exchange. wrote reports whether the
// whole request was written to the connection: before that nothing can
// have been processed upstream.
func transportError(ep endpoint, err error, wrote bool) *providers.Error {
	code := CodeTransport
	if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		code = CodeTimeout
	}
	pe := &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount, Code: code, Err: err}
	switch {
	case !wrote:
		pe.Message = ep.name + " request not sent"
	case ep.mutating:
		pe.Class = providers.ClassAmbiguous
		pe.Message = ep.name + " request sent, no answer: it may have been executed"
	default:
		pe.Message = ep.name + " request sent, no answer"
	}
	return pe
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// noTokenError is returned without any network call when the account has
// no token.
func noTokenError() *providers.Error {
	return &providers.Error{
		Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount, Code: CodeNoToken,
		Message: "provider account has no token: " + CodeTokenIsNull.Description(),
	}
}

// badRequest is a request this adapter refuses before sending.
func badRequest(scope providers.ErrorScope, msg string) *providers.Error {
	return &providers.Error{Class: providers.ClassPermanent, Scope: scope, Code: CodeBadRequest, Message: msg}
}

// retryAfter parses a Retry-After header (seconds or HTTP date).
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}
