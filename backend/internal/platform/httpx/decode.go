package httpx

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// Codes used in the *Error and FieldError values returned by DecodeJSON and
// RequestErrorHandler. They are part of the public error contract.
const (
	// CodeInvalidJSON is the top-level code of every 400 body-decoding error.
	CodeInvalidJSON = "invalid_json"
	// CodeInvalidRequest is the top-level code of other request-binding
	// errors (path/query parameters) reported by RequestErrorHandler.
	CodeInvalidRequest = "invalid_request"

	// Field-level codes (FieldError.Code).
	FieldCodeEmptyBody     = "empty_body"     // no body at all
	FieldCodeMalformedJSON = "malformed_json" // syntax error or truncated body
	FieldCodeNotSingle     = "not_single"     // trailing data after the first value
	FieldCodeNullBody      = "null_body"      // the body is the literal null
	FieldCodeInvalidType   = "invalid_type"   // value has the wrong JSON type
	FieldCodeUnknownField  = "unknown_field"  // field not in the schema
	FieldCodeInvalidValue  = "invalid_value"  // rejected by a type's own decoder
)

// DecodeJSON decodes a JSON request body into v. It enforces:
//
//   - at most maxBytes bytes (otherwise 413 "payload_too_large");
//   - exactly one JSON value (trailing data, including stray "}" or "]",
//     is rejected) that is not the literal null;
//   - no fields unknown to v.
//
// Every failure is returned as an *Error (400 "invalid_json" with one
// FieldError, or 413) whose messages are fixed strings: Go type names and
// decoder internals never reach the client. A *json.InvalidUnmarshalError
// (v not a non-nil pointer — a programming bug) becomes a 500.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return decodeError(err, maxBytes)
	}
	// Exactly one value: the next read must hit EOF. A stray "}" or "]"
	// surfaces here as a syntax error, an extra value as nil.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return PayloadTooLarge(maxBytes)
		}
		return BadRequest(CodeInvalidJSON, "Invalid JSON body",
			FieldError{Code: FieldCodeNotSingle, Message: "body must contain a single JSON value"})
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return BadRequest(CodeInvalidJSON, "Invalid JSON body",
			FieldError{Code: FieldCodeNullBody, Message: "body must not be null"})
	}
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(v); err != nil {
		return decodeError(err, maxBytes)
	}
	return nil
}

// RequestErrorHandler returns a function with the signature oapi-codegen
// expects for StrictHTTPServerOptions.RequestErrorHandlerFunc and for the
// generated wrapper's ErrorHandlerFunc. Body-decoding errors get exactly
// the same mapping as DecodeJSON (413, invalid_type with field path, …);
// any other binding error (bad path/query parameter) becomes 400
// "invalid_request" with a fixed message. The raw error is logged at debug
// level only. Generated strict handlers do not limit body size: wrap the
// router with http.MaxBytesHandler (or similar) and pass the same maxBytes
// here so oversized bodies map to 413.
func RequestErrorHandler(log *slog.Logger, maxBytes int64) func(w http.ResponseWriter, r *http.Request, err error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if log != nil {
			log.DebugContext(r.Context(), "request rejected", "err", err, "request_id", RequestID(r.Context()), "path", LogPath(r.URL.Path))
		}
		var e *Error
		switch {
		case errors.As(err, &e) && e != nil:
			// Already an API error (e.g. from a custom binder).
		case isDecodeError(err):
			e = decodeError(err, maxBytes)
		default:
			e = BadRequest(CodeInvalidRequest, "Invalid request parameters")
		}
		WriteError(w, r, log, e)
	}
}

// ResponseErrorHandler returns a function for oapi-codegen's
// StrictHTTPServerOptions.ResponseErrorHandlerFunc: *Error values returned
// by strict handlers are rendered as problems, anything else as a logged
// 500 (see WriteError).
func ResponseErrorHandler(log *slog.Logger) func(w http.ResponseWriter, r *http.Request, err error) {
	return func(w http.ResponseWriter, r *http.Request, err error) { WriteError(w, r, log, err) }
}

// isDecodeError reports whether err came from decoding a JSON body.
func isDecodeError(err error) bool {
	var (
		mbe *http.MaxBytesError
		ute *json.UnmarshalTypeError
		se  *json.SyntaxError
	)
	_, unknown := unknownField(err)
	return errors.As(err, &mbe) || errors.As(err, &ute) || errors.As(err, &se) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || unknown
}

// decodeError maps an encoding/json (or body read) error to a client-safe
// *Error.
func decodeError(err error, maxBytes int64) *Error {
	var (
		mbe *http.MaxBytesError
		ute *json.UnmarshalTypeError
		se  *json.SyntaxError
		iue *json.InvalidUnmarshalError
	)
	bad := func(fe FieldError) *Error { return BadRequest(CodeInvalidJSON, "Invalid JSON body", fe) }
	switch {
	case errors.As(err, &mbe):
		return PayloadTooLarge(maxBytes)
	case errors.As(err, &iue):
		return Internal(err)
	case errors.Is(err, io.EOF):
		return bad(FieldError{Code: FieldCodeEmptyBody, Message: "request body is empty"})
	case errors.Is(err, io.ErrUnexpectedEOF), errors.As(err, &se):
		return bad(FieldError{Code: FieldCodeMalformedJSON, Message: "request body is not valid JSON"})
	case errors.As(err, &ute):
		msg := "must be " + jsonTypeName(ute.Type)
		if ute.Field == "" {
			msg = "request body " + msg
		}
		return bad(FieldError{Field: ute.Field, Code: FieldCodeInvalidType, Message: msg})
	}
	if name, ok := unknownField(err); ok {
		return bad(FieldError{Field: name, Code: FieldCodeUnknownField, Message: "unknown field"})
	}
	// Errors returned by a type's own UnmarshalJSON/UnmarshalText, or a
	// failed body read: never echo them.
	return bad(FieldError{Code: FieldCodeInvalidValue, Message: "request body contains an invalid value"})
}

// unknownField extracts the field name from encoding/json's untyped
// DisallowUnknownFields error (`json: unknown field "name"`).
func unknownField(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	msg := err.Error()
	i := strings.Index(msg, "json: unknown field ")
	if i < 0 {
		return "", false
	}
	name, uerr := strconv.Unquote(msg[i+len("json: unknown field "):])
	if uerr != nil {
		return "", true
	}
	return name, true
}

var textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()

// jsonTypeName describes the JSON type a Go type expects, with an article.
func jsonTypeName(t reflect.Type) string {
	if t == nil {
		return "a different type"
	}
	if t.Implements(textUnmarshalerType) || reflect.PointerTo(t).Implements(textUnmarshalerType) {
		return "a string"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return jsonTypeName(t.Elem())
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return "a base64 string"
		}
		return "an array"
	case reflect.Map, reflect.Struct:
		return "an object"
	default:
		return "a different type"
	}
}
