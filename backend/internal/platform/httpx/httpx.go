// Package httpx holds HTTP conventions shared by the Admin API and Public
// API: JSON responses, RFC 9457 problem errors with stable codes, request
// body decoding, and common middleware.
//
// Routers install the standard middleware chain with
//
//	r.Use(httpx.StandardMiddleware(log)...)
//
// which is RequestIDMiddleware → AccessLog → Recoverer, in that order, so
// panics are recovered inside the access logger and show up there as 500s.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// Error is an API error. Code is a stable, documented machine identifier
// (snake_case, e.g. "insufficient_balance"); Title is a short human summary
// (Persian for admin-facing errors is fine); Detail is optional.
type Error struct {
	Status int          `json:"status"`
	Code   string       `json:"code"`
	Title  string       `json:"title"`
	Detail string       `json:"detail,omitempty"`
	Fields []FieldError `json:"errors,omitempty"`
	Err    error        `json:"-"` // internal cause, never serialized
}

// FieldError describes one invalid input field. Field is the dotted JSON
// path ("items.0.amount"); empty when the problem is the body as a whole.
// Code is a stable snake_case identifier; Message is a fixed English hint
// that never contains internal (Go) details.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

// BadRequest is a 400 with a stable code and optional field errors.
func BadRequest(code, title string, fields ...FieldError) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Title: title, Fields: fields}
}

// Unauthorized is a 401 "unauthorized" (missing or invalid credentials).
func Unauthorized() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Title: "Authentication required"}
}

// Forbidden is a 403 "forbidden" (authenticated but not permitted).
func Forbidden() *Error {
	return &Error{Status: http.StatusForbidden, Code: "forbidden", Title: "Permission denied"}
}

// NotFound is a 404 "not_found"; what names the missing resource.
func NotFound(what string) *Error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Title: what + " not found"}
}

// Conflict is a 409 with a stable code.
func Conflict(code, title string) *Error {
	return &Error{Status: http.StatusConflict, Code: code, Title: title}
}

// PayloadTooLarge is a 413 "payload_too_large" for request bodies larger
// than maxBytes.
func PayloadTooLarge(maxBytes int64) *Error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Title: "Request body too large",
		Detail: "maximum body size is " + strconv.FormatInt(maxBytes, 10) + " bytes"}
}

// Unprocessable is a 422 with a stable code (semantically invalid input).
func Unprocessable(code, title string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: code, Title: title}
}

// TooManyRequests is a 429 "rate_limited"; the hint is put in Detail.
func TooManyRequests(retryAfter time.Duration) *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Title: "Too many requests",
		Detail: "retry after " + retryAfter.Round(time.Second).String()}
}

// Internal is a 500 "internal"; err is logged, never sent to the client.
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: "internal", Title: "Internal error", Err: err}
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// problem is the RFC 9457 body.
type problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Code      string       `json:"code"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	RequestID string       `json:"requestId,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

// StatusClientClosedRequest (nginx's 499) is what WriteError writes, and
// the access log records, for a request whose client cancelled it before
// the handler finished.
const StatusClientClosedRequest = 499

// clientCancelled reports whether r's context was cancelled: the client
// closed the connection (or, rarely, the server's hard shutdown cancelled
// it). A deadline is not a cancellation: a server-side timeout stays a
// logged 500.
func clientCancelled(r *http.Request) bool {
	return errors.Is(r.Context().Err(), context.Canceled)
}

// WriteError renders err as application/problem+json. Values that are not
// an *Error — including nil and a typed-nil *Error — become 500 "internal"
// and are logged with the request id; internals are never leaked to the
// client. A 5xx for a request the client cancelled is written as 499
// without a body and logged at debug level only. log may be nil (then
// nothing is logged).
func WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var e *Error
	if !errors.As(err, &e) || e == nil {
		if err == nil {
			err = errors.New("httpx: WriteError called with nil error")
		}
		e = Internal(err)
	}
	rid := RequestID(r.Context())
	if e.Status >= 500 && clientCancelled(r) {
		// The client went away (closed the tab, navigated) before the
		// handler finished, so the error is a consequence of that, not a
		// server fault: no ERROR log, and 499 in the access log instead
		// of 500. Nobody reads the response, so no body is written.
		if log != nil {
			log.DebugContext(r.Context(), "request cancelled by client", "err", err, "request_id", rid, "path", LogPath(r.URL.Path))
		}
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	if e.Status >= 500 && log != nil {
		log.ErrorContext(r.Context(), "request failed", "err", err, "request_id", rid, "path", LogPath(r.URL.Path))
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(problem{
		Type:      "https://docs.tekmapayamak.ir/errors/" + e.Code,
		Title:     e.Title,
		Status:    e.Status,
		Code:      e.Code,
		Detail:    e.Detail,
		Instance:  r.URL.Path,
		RequestID: rid,
		Errors:    e.Fields,
	})
}
