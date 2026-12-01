// Package serve runs HTTP servers with bounded graceful shutdown.
//
// Shutdown contract: when ctx is cancelled the server stops accepting
// connections and waits up to shutdownTimeout for in-flight requests. If
// they have not finished by then, every remaining connection is closed and
// every request context (r.Context()) is cancelled, so handlers abort their
// database work and release pool connections. That guarantees the caller's
// subsequent pgxpool.Close does not block on a stuck handler.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// HTTP listens on addr and serves h until ctx is cancelled, then shuts down
// as described in the package doc. It returns nil after a clean shutdown,
// the listen/serve error if the server fails, or a non-nil error if the
// drain timed out and connections had to be closed forcibly.
func HTTP(ctx context.Context, log *slog.Logger, name, addr string, h http.Handler, shutdownTimeout time.Duration) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("%s: listen %s: %w", name, addr, err)
	}
	return Serve(ctx, log, name, ln, h, shutdownTimeout)
}

// Serve is HTTP on an existing listener (tests use "127.0.0.1:0"). It takes
// ownership of ln and closes it.
func Serve(ctx context.Context, log *slog.Logger, name string, ln net.Listener, h http.Handler, shutdownTimeout time.Duration) error {
	// Every request context derives from hardCtx, which is cancelled only
	// when the graceful drain times out (or the server fails).
	hardCtx, hardCancel := context.WithCancel(context.WithoutCancel(ctx))
	defer hardCancel()

	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		BaseContext:       func(net.Listener) context.Context { return hardCtx },
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("http listening", "server", name, "addr", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("%s: %w", name, err)
		}
		close(errCh)
	}()
	select {
	case err := <-errCh:
		// Serve failed before shutdown was requested.
		hardCancel()
		return errors.Join(err, srv.Close())
	case <-ctx.Done():
	}

	if shutdownTimeout <= 0 {
		shutdownTimeout = time.Nanosecond // treat as "no grace": close immediately
	}
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	log.Info("http shutting down", "server", name, "timeout", shutdownTimeout)
	if err := srv.Shutdown(sctx); err != nil {
		// Drain timed out: cancel request contexts and drop connections so
		// handlers stop and return their pool connections.
		hardCancel()
		closeErr := srv.Close()
		log.Warn("http shutdown timed out; closed remaining connections", "server", name, "err", err)
		return errors.Join(fmt.Errorf("%s: shutdown: %w", name, err), closeErr)
	}
	return nil
}
