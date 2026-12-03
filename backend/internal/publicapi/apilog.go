package publicapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/tenant"
)

// callRecorder stores one API call (tenant.APILogWriter).
type callRecorder interface {
	Record(c tenant.APICall)
}

// callRecorderOf returns the App's API call log writer, or nil when the
// identity services are not wired.
func callRecorderOf(a *app.App) callRecorder {
	if cs := a.Customers(); cs != nil && cs.APILogs != nil {
		return cs.APILogs
	}
	return nil
}

// maxErrorPeek bounds how much of an error response is kept to read its
// problem code; bodies themselves are never stored.
const maxErrorPeek = 4 << 10

// recordCalls logs every request authenticated with an API key (placed
// after authenticate, so rate-limited calls are logged too): method, path
// with phone numbers masked (httpx.LogPath), status, duration, client IP,
// key and, for a problem+json error, its code. Never bodies.
func recordCalls(rec callRecorder, clk clock.Clock) func(http.Handler) http.Handler {
	if clk == nil {
		clk = clock.System{}
	}
	return func(next http.Handler) http.Handler {
		if rec == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := tenant.APIKeyFrom(r.Context())
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			start := clk.Now()
			cw := &callWriter{ResponseWriter: w}
			defer func() {
				status := cw.status
				if status == 0 {
					status = http.StatusOK
				}
				c := tenant.APICall{TenantID: p.TenantID, APIKeyID: p.KeyID, Method: r.Method, Path: httpx.LogPath(r.URL.Path),
					Status: status, DurationMs: int(clk.Now().Sub(start) / time.Millisecond), IP: clientIP(r), At: start}
				if status >= 400 {
					c.ErrorCode = problemCode(w.Header().Get("Content-Type"), cw.peek.Bytes())
				}
				rec.Record(c)
			}()
			next.ServeHTTP(cw, r)
		})
	}
}

// clientIP is the client address authenticate resolved (httpx.ClientIP
// with PUBLIC_TRUSTED_PROXIES), kept in the audit actor.
func clientIP(r *http.Request) string { return audit.ActorFrom(r.Context()).IP }

// problemCode returns the "code" of a problem+json body ("" otherwise).
func problemCode(contentType string, body []byte) string {
	if !strings.HasPrefix(contentType, "application/problem+json") || len(body) == 0 {
		return ""
	}
	var p struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(body, &p) != nil {
		return ""
	}
	return p.Code
}

// callWriter records the status and the start of an error body.
type callWriter struct {
	http.ResponseWriter
	status int
	peek   bytes.Buffer
}

func (c *callWriter) WriteHeader(code int) {
	if c.status == 0 && code >= 200 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *callWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.status >= 400 && c.peek.Len() < maxErrorPeek {
		c.peek.Write(b[:min(len(b), maxErrorPeek-c.peek.Len())])
	}
	return c.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (c *callWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
