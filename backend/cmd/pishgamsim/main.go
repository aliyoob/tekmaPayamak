// Command pishgamsim serves the PishgamRayan simulator (web service API 2.3
// and SmartSMS API 2.8, see package pishgamsim) for local development, so
// no process ever calls the real provider. Owner: pishgamrayan session.
//
// It listens on PISHGAMSIM_ADDR (per-session port, see CLAUDE.md "Local
// dev"; make env writes it to .env) and accepts the token given by -token
// (default "sim-token"). Point a provider account at it with
//
//	{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:8284"}
//
// and the account secret "sim-token" (PROVIDER_BASE_URL_ALLOWLIST lists the
// session's simulator in dev). The scripting API is under /__sim/ (see
// pishgamsim/control.go), e.g.
//
//	curl -X POST 127.0.0.1:8284/__sim/inbound -d '{"line":"5000123321123","from":"09121234567","text":"لغو11"}'
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pishgamsim:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		token        = flag.String("token", pishgamsim.DefaultToken, "comma-separated tokens accepted in the Authorization header")
		allowedIPs   = flag.String("allowed-ips", "", "comma-separated client IPs accepted (empty = any); others get statusCode 35")
		credit       = flag.Int64("credit", 1_000_000_000, "initial credit (rial)")
		blacklist    = flag.String("blacklist", "", "comma-separated canonical numbers on the blacklist")
		blockLinks   = flag.Bool("block-links", false, "refuse texts with links (statusCode 6)")
		errorsAsHTTP = flag.Bool("errors-as-http", false, "answer every error code with a non-2xx HTTP status")
		approveAfter = flag.Duration("voice-approve-after", 2*time.Second, "approve uploaded voice files after this delay")
		readyAfter   = flag.Duration("smart-ready-after", time.Second, "complete SmartSMS requests after this delay")
	)
	flag.Parse()

	addr := os.Getenv("PISHGAMSIM_ADDR")
	if addr == "" {
		return errors.New("PISHGAMSIM_ADDR is not set (run `make env session=<name>` and load .env)")
	}
	log := logx.New(envOr("LOG_LEVEL", "info"), envOr("LOG_FORMAT", "text"))

	sim := pishgamsim.New(pishgamsim.Options{
		Tokens:            split(*token),
		AllowedIPs:        split(*allowedIPs),
		Log:               log,
		Credit:            *credit,
		Blacklist:         split(*blacklist),
		BlockLinks:        *blockLinks,
		ErrorsAsHTTP:      *errorsAsHTTP,
		VoiceApproveAfter: *approveAfter,
		SmartReadyAfter:   *readyAfter,
		ControlAPI:        true,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("pishgamsim listening", slog.String("addr", addr), slog.String("control", "http://"+addr+"/__sim/state"))
	err := sim.ListenAndServe(ctx, addr)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	log.Info("pishgamsim stopped")
	return err
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
