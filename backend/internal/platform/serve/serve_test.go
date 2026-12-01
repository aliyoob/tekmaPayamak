package serve

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeShutdown(t *testing.T) {
	tests := []struct {
		name            string
		handlerDuration time.Duration // how long the in-flight handler wants to run
		shutdownTimeout time.Duration
		wantErr         bool
		wantCtxCanceled bool // handler must observe r.Context() cancellation
	}{
		{name: "in-flight request drains", handlerDuration: 50 * time.Millisecond, shutdownTimeout: 2 * time.Second},
		{name: "stuck request is cancelled after timeout", handlerDuration: 10 * time.Second, shutdownTimeout: 100 * time.Millisecond, wantErr: true, wantCtxCanceled: true},
		{name: "zero timeout closes immediately", handlerDuration: 10 * time.Second, shutdownTimeout: 0, wantErr: true, wantCtxCanceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			handlerDone := make(chan error, 1)
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-time.After(tt.handlerDuration):
					w.WriteHeader(http.StatusNoContent)
					handlerDone <- nil
				case <-r.Context().Done():
					handlerDone <- r.Context().Err()
				}
			})
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			serveErr := make(chan error, 1)
			go func() {
				serveErr <- Serve(ctx, slog.New(slog.DiscardHandler), "test", ln, h, tt.shutdownTimeout)
			}()

			go func() {
				resp, err := http.Get("http://" + ln.Addr().String() + "/")
				if err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("request never reached the handler")
			}
			cancel()

			select {
			case err := <-serveErr:
				if (err != nil) != tt.wantErr {
					t.Fatalf("Serve() = %v, wantErr %v", err, tt.wantErr)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Serve did not return after shutdown")
			}
			select {
			case herr := <-handlerDone:
				gotCanceled := errors.Is(herr, context.Canceled)
				if gotCanceled != tt.wantCtxCanceled {
					t.Fatalf("handler err = %v, want canceled=%v", herr, tt.wantCtxCanceled)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("handler still running after Serve returned")
			}
		})
	}
}

func TestHTTPListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	err = HTTP(context.Background(), slog.New(slog.DiscardHandler), "test", ln.Addr().String(), http.NotFoundHandler(), time.Second)
	if err == nil {
		t.Fatal("HTTP on a busy port returned nil")
	}
}
