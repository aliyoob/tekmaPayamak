package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"tekmapayamak/internal/platform/ids"
)

type ctxKey int

const requestIDKey ctxKey = iota

// HeaderRequestID is propagated from clients when present and valid.
const HeaderRequestID = "X-Request-Id"

// StandardMiddleware returns the middleware chain every router installs,
// outermost first: RequestIDMiddleware, AccessLog, Recoverer. The order
// matters: Recoverer sits inside AccessLog so a recovered panic is logged
// as a 500 access-log line, and both see the request id.
func StandardMiddleware(log *slog.Logger) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{RequestIDMiddleware, AccessLog(log), Recoverer(log)}
}

// RequestID returns the request id stored by the RequestIDMiddleware.
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(requestIDKey).(string)
	return s
}

// RequestIDMiddleware assigns every request an id (accepting a sane client
// value) and echoes it in the response header.
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.Header.Get(HeaderRequestID)
		if !validRequestID(rid) {
			rid = ids.NewString()
		}
		w.Header().Set(HeaderRequestID, rid)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, rid)))
	})
}

func validRequestID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c == '-' || c == '_' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

// Recoverer converts panics into 500 problem responses and logs the stack.
//
// If the handler already started the response (headers sent), a problem
// body can no longer be written cleanly; Recoverer then logs the panic and
// re-panics with http.ErrAbortHandler so net/http aborts the connection and
// the client sees a failed request instead of a 200 with a corrupted body.
// A panic with http.ErrAbortHandler itself is passed through untouched.
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := recorderFor(w)
			defer func() {
				p := recover()
				if p == nil {
					return
				}
				if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(p)
				}
				log.ErrorContext(r.Context(), "panic", "panic", p, "stack", string(debug.Stack()),
					"request_id", RequestID(r.Context()), "path", LogPath(r.URL.Path), "headers_sent", rec.wroteHeader)
				if rec.wroteHeader {
					panic(http.ErrAbortHandler)
				}
				WriteError(rec, r, nil, Internal(errors.New("panic")))
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// statusRecorder tracks what a handler sent. status is the first final
// (non-1xx) status code; later WriteHeader calls are forwarded unchanged
// (net/http ignores them) but not recorded.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	bytes       int
}

// recorderFor reuses an outer recorder (AccessLog) or wraps w in a new one.
func recorderFor(w http.ResponseWriter) *statusRecorder {
	if rec, ok := w.(*statusRecorder); ok {
		return rec
	}
	return &statusRecorder{ResponseWriter: w}
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader && code >= 200 {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.status = http.StatusOK
		s.wroteHeader = true
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Flush implements http.Flusher (flushing sends the headers).
func (s *statusRecorder) Flush() {
	if !s.wroteHeader {
		s.status = http.StatusOK
		s.wroteHeader = true
	}
	_ = http.NewResponseController(s.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// AccessLog logs one line per request, including requests whose handler
// panicked (status 500 when nothing was sent yet, plus aborted=true). A
// handler that returns without writing is logged as 200, which is what
// net/http sends. It never logs bodies or query strings (they may carry
// phone numbers or secrets), and phone numbers in the path are masked
// (LogPath).
func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := recorderFor(w)
			completed := false
			defer func() {
				status := rec.status
				attrs := []any{"method", r.Method, "path", LogPath(r.URL.Path)}
				switch {
				case completed && !rec.wroteHeader:
					status = http.StatusOK
				case !completed:
					// A panic (or runtime.Goexit) is unwinding through us.
					if !rec.wroteHeader {
						status = http.StatusInternalServerError
					}
					attrs = append(attrs, "aborted", true)
				}
				attrs = append(attrs, "status", status, "bytes", rec.bytes,
					"dur_ms", time.Since(start).Milliseconds(), "request_id", RequestID(r.Context()))
				log.InfoContext(r.Context(), "http", attrs...)
			}()
			next.ServeHTTP(rec, r)
			completed = true
		})
	}
}
