package httpx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWriteErrorClientCancelled(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel2()
	for _, tc := range []struct {
		name       string
		ctx        context.Context
		err        error
		wantStatus int
		wantError  bool // an ERROR log line
	}{
		{"client cancelled", cancelled, errors.New("timeout: context already done: context canceled"), StatusClientClosedRequest, false},
		{"cancelled but a client error", cancelled, NotFound("thing"), http.StatusNotFound, false},
		{"server deadline", expired, context.DeadlineExceeded, http.StatusInternalServerError, true},
		{"server fault", context.Background(), errors.New("boom"), http.StatusInternalServerError, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			r := httptest.NewRequest(http.MethodGet, "/admin/v1/templates", nil).WithContext(tc.ctx)
			w := httptest.NewRecorder()
			WriteError(w, r, log, tc.err)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := strings.Contains(logs.String(), "level=ERROR"); got != tc.wantError {
				t.Fatalf("ERROR logged = %v, want %v; logs: %s", got, tc.wantError, logs.String())
			}
			if tc.wantStatus == StatusClientClosedRequest && w.Body.Len() != 0 {
				t.Fatalf("body written for a cancelled request: %s", w.Body.String())
			}
		})
	}
}
