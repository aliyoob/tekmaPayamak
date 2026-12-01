package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// syncBuffer is a goroutine-safe log sink (handlers run on server goroutines).
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (s *syncBuffer) lines() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(s.b.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err == nil {
			out = append(out, m)
		}
	}
	return out
}

func accessLine(t *testing.T, buf *syncBuffer) map[string]any {
	t.Helper()
	for _, l := range buf.lines() {
		if l["msg"] == "http" {
			return l
		}
	}
	t.Fatalf("no access-log line in %v", buf.lines())
	return nil
}

func TestStandardMiddleware(t *testing.T) {
	tests := []struct {
		name        string
		handler     http.HandlerFunc
		wantStatus  int  // status the client receives (0 = request must fail)
		wantProblem bool // client body is a problem document
		wantLogged  int  // status in the access log
		wantAborted bool
		wantPanic   bool // an ERROR "panic" line is logged
	}{
		{
			name:       "plain json",
			handler:    func(w http.ResponseWriter, r *http.Request) { WriteJSON(w, http.StatusCreated, map[string]int{"a": 1}) },
			wantStatus: http.StatusCreated, wantLogged: http.StatusCreated,
		},
		{
			name:       "empty handler logs 200",
			handler:    func(w http.ResponseWriter, r *http.Request) {},
			wantStatus: http.StatusOK, wantLogged: http.StatusOK,
		},
		{
			name: "first WriteHeader wins",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusAccepted)
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantStatus: http.StatusAccepted, wantLogged: http.StatusAccepted,
		},
		{
			name: "informational header is not final",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusEarlyHints)
				w.WriteHeader(http.StatusNoContent)
			},
			wantStatus: http.StatusNoContent, wantLogged: http.StatusNoContent,
		},
		{
			name:       "early panic becomes logged 500 problem",
			handler:    func(w http.ResponseWriter, r *http.Request) { panic("boom") },
			wantStatus: http.StatusInternalServerError, wantProblem: true, wantLogged: http.StatusInternalServerError, wantPanic: true,
		},
		{
			name: "late panic aborts the connection",
			handler: func(w http.ResponseWriter, r *http.Request) {
				WriteJSON(w, http.StatusOK, map[string][]int{"items": {1, 2}})
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				panic("late")
			},
			wantStatus: 0, wantLogged: http.StatusOK, wantAborted: true, wantPanic: true,
		},
		{
			name: "typed nil *Error is a 500, not a crash",
			handler: func(w http.ResponseWriter, r *http.Request) {
				var e *Error
				WriteError(w, r, nil, e)
			},
			wantStatus: http.StatusInternalServerError, wantProblem: true, wantLogged: http.StatusInternalServerError,
		},
		{
			name:       "nil error is a 500",
			handler:    func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, nil, nil) },
			wantStatus: http.StatusInternalServerError, wantProblem: true, wantLogged: http.StatusInternalServerError,
		},
		{
			name:       "api error passes through",
			handler:    func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, nil, Conflict("dup", "Duplicate")) },
			wantStatus: http.StatusConflict, wantProblem: true, wantLogged: http.StatusConflict,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := &syncBuffer{}
			log := slog.New(slog.NewJSONHandler(buf, nil))
			var h http.Handler = tt.handler
			mws := StandardMiddleware(log)
			for i := len(mws) - 1; i >= 0; i-- {
				h = mws[i](h)
			}
			srv := httptest.NewServer(h)
			srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
			defer srv.Close()

			resp, err := http.Get(srv.URL + "/x?msisdn=989121234567")
			var body []byte
			if err == nil {
				body, err = io.ReadAll(resp.Body)
				resp.Body.Close()
			}
			if tt.wantStatus == 0 {
				if err == nil {
					t.Fatalf("request succeeded (status %d, body %q); want aborted connection", resp.StatusCode, body)
				}
			} else {
				if err != nil {
					t.Fatalf("request failed: %v", err)
				}
				if resp.StatusCode != tt.wantStatus {
					t.Fatalf("status = %d, want %d (body %q)", resp.StatusCode, tt.wantStatus, body)
				}
				isProblem := strings.HasPrefix(resp.Header.Get("Content-Type"), "application/problem+json")
				if isProblem != tt.wantProblem {
					t.Fatalf("problem content-type = %v, want %v", isProblem, tt.wantProblem)
				}
				if tt.wantProblem {
					var p problem
					if err := json.Unmarshal(body, &p); err != nil {
						t.Fatalf("problem body %q: %v", body, err)
					}
					if p.RequestID == "" || p.RequestID != resp.Header.Get(HeaderRequestID) {
						t.Fatalf("problem requestId = %q, header %q", p.RequestID, resp.Header.Get(HeaderRequestID))
					}
				}
			}

			line := accessLine(t, buf)
			if got := int(line["status"].(float64)); got != tt.wantLogged {
				t.Fatalf("logged status = %d, want %d", got, tt.wantLogged)
			}
			if aborted, _ := line["aborted"].(bool); aborted != tt.wantAborted {
				t.Fatalf("logged aborted = %v, want %v", aborted, tt.wantAborted)
			}
			if line["request_id"] == "" {
				t.Fatal("access log has no request_id")
			}
			if strings.Contains(buf.String(), "989121234567") {
				t.Fatal("query string leaked into logs")
			}
			var sawPanic bool
			for _, l := range buf.lines() {
				if l["msg"] == "panic" {
					sawPanic = true
				}
			}
			if sawPanic != tt.wantPanic {
				t.Fatalf("panic logged = %v, want %v", sawPanic, tt.wantPanic)
			}
		})
	}
}

func TestRecovererWithoutAccessLog(t *testing.T) {
	h := Recoverer(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(errors.New("boom"))
	}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "boom") {
		t.Fatalf("panic value leaked: %s", rr.Body.String())
	}
}

func TestRecovererPassesAbortHandler(t *testing.T) {
	h := Recoverer(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if p := recover(); p != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", p)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestRequestIDMiddleware(t *testing.T) {
	tests := []struct {
		name   string
		header string
		keep   bool
	}{
		{"valid client id kept", "abc-123_X.y", true},
		{"missing id generated", "", false},
		{"invalid chars replaced", "bad id<script>", false},
		{"too long replaced", strings.Repeat("a", 65), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen string
			h := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = RequestID(r.Context())
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set(HeaderRequestID, tt.header)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if seen == "" || rr.Header().Get(HeaderRequestID) != seen {
				t.Fatalf("ctx id %q, header %q", seen, rr.Header().Get(HeaderRequestID))
			}
			if (seen == tt.header) != tt.keep {
				t.Fatalf("id = %q, header %q, keep %v", seen, tt.header, tt.keep)
			}
		})
	}
	if RequestID(context.Background()) != "" {
		t.Fatal("RequestID on empty ctx")
	}
}
