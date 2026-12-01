package httpx

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type decodeItem struct {
	Amount int64 `json:"amount"`
}

type decodeReq struct {
	Amount int64        `json:"amount"`
	Name   string       `json:"name"`
	At     time.Time    `json:"at"`
	Items  []decodeItem `json:"items"`
}

func TestDecodeJSON(t *testing.T) {
	const max = 64
	tests := []struct {
		name       string
		body       string
		wantStatus int    // 0 = success
		wantField  string // FieldError.Field
		wantCode   string // FieldError.Code
	}{
		{name: "valid", body: `{"amount":5,"name":"x"}`},
		{name: "valid with trailing whitespace", body: "{\"amount\":5}\n\t "},
		{name: "empty body", body: ``, wantStatus: 400, wantCode: FieldCodeEmptyBody},
		{name: "truncated", body: `{"amount":`, wantStatus: 400, wantCode: FieldCodeMalformedJSON},
		{name: "syntax error", body: `{"amount" 5}`, wantStatus: 400, wantCode: FieldCodeMalformedJSON},
		{name: "trailing brace", body: `{"amount":1}}`, wantStatus: 400, wantCode: FieldCodeNotSingle},
		{name: "trailing brackets", body: `{"amount":1}   ]]]`, wantStatus: 400, wantCode: FieldCodeNotSingle},
		{name: "two values", body: `{"amount":1} {"amount":2}`, wantStatus: 400, wantCode: FieldCodeNotSingle},
		{name: "null body", body: ` null `, wantStatus: 400, wantCode: FieldCodeNullBody},
		{name: "wrong type", body: `{"amount":"x"}`, wantStatus: 400, wantField: "amount", wantCode: FieldCodeInvalidType},
		{name: "wrong nested type", body: `{"items":[{"amount":"y"}]}`, wantStatus: 400, wantField: "items.0.amount", wantCode: FieldCodeInvalidType},
		{name: "fraction for integer", body: `{"amount":1.5}`, wantStatus: 400, wantField: "amount", wantCode: FieldCodeInvalidType},
		{name: "array body", body: `[1,2]`, wantStatus: 400, wantField: "", wantCode: FieldCodeInvalidType},
		{name: "unknown field", body: `{"amount":1,"bogus":true}`, wantStatus: 400, wantField: "bogus", wantCode: FieldCodeUnknownField},
		{name: "bad time value", body: `{"at":"yesterday"}`, wantStatus: 400, wantCode: FieldCodeInvalidValue},
		{name: "oversized value", body: `{"name":"` + strings.Repeat("a", 100) + `"}`, wantStatus: 413},
		{name: "valid value then oversized whitespace", body: `{"amount":1}` + strings.Repeat(" ", 100), wantStatus: 413},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			var v decodeReq
			err := DecodeJSON(httptest.NewRecorder(), r, &v, max)
			if tt.wantStatus == 0 {
				if err != nil {
					t.Fatalf("DecodeJSON = %v", err)
				}
				if v.Amount != 5 {
					t.Fatalf("decoded %+v", v)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("DecodeJSON = %v, want *Error", err)
			}
			if e.Status != tt.wantStatus {
				t.Fatalf("status = %d, want %d (%v)", e.Status, tt.wantStatus, e)
			}
			if tt.wantStatus == 413 {
				if e.Code != "payload_too_large" {
					t.Fatalf("code = %q", e.Code)
				}
				return
			}
			if e.Code != CodeInvalidJSON || len(e.Fields) != 1 {
				t.Fatalf("error = %+v", e)
			}
			fe := e.Fields[0]
			if fe.Code != tt.wantCode || fe.Field != tt.wantField {
				t.Fatalf("field error = %+v, want field %q code %q", fe, tt.wantField, tt.wantCode)
			}
			for _, leak := range []string{"Go ", "int64", "decodeReq", "httpx", "json:"} {
				if strings.Contains(fe.Message, leak) || strings.Contains(e.Title, leak) {
					t.Fatalf("message %q leaks %q", fe.Message, leak)
				}
			}
		})
	}
}

func TestDecodeJSONProgrammingError(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
	var v decodeReq
	err := DecodeJSON(httptest.NewRecorder(), r, v, 64) // not a pointer
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusInternalServerError {
		t.Fatalf("DecodeJSON(non-pointer) = %v, want 500", err)
	}
}

func TestRequestErrorHandler(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"wrapped decode error", fmt.Errorf("can't decode JSON body: %w", &http.MaxBytesError{Limit: 10}), 413, "payload_too_large"},
		{"empty body", fmt.Errorf("can't decode JSON body: %w", io.EOF), 400, CodeInvalidJSON},
		{"param error", errors.New("Invalid format for parameter limit: strconv.ParseInt: parsing \"x\""), 400, CodeInvalidRequest},
		{"api error", Conflict("dup", "Duplicate"), 409, "dup"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			RequestErrorHandler(slog.New(slog.DiscardHandler), 10)(rr, httptest.NewRequest(http.MethodGet, "/", nil), tt.err)
			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rr.Code, tt.wantStatus)
			}
			if !strings.Contains(rr.Body.String(), `"code":"`+tt.wantCode+`"`) {
				t.Fatalf("body %s lacks code %q", rr.Body.String(), tt.wantCode)
			}
			if strings.Contains(rr.Body.String(), "strconv") {
				t.Fatalf("internal error leaked: %s", rr.Body.String())
			}
		})
	}
}
