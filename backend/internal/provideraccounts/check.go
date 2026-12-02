package provideraccounts

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/providers"
)

// checkTimeout bounds one admin check (all probes together). It must stay
// below the Admin API's WriteTimeout (60s, platform/serve) and that below
// the admin panel's proxy timeout (ADMIN_API_TIMEOUT_MS, 70s by default,
// admin/src/server/admin-proxy.ts), so a slow provider's structured
// CheckReport (timeout code, egress IP) always reaches the operator.
const checkTimeout = 45 * time.Second

// CheckReport is the outcome of Check (core.yaml ProviderCheck).
type CheckReport struct {
	OK        bool
	CheckedAt time.Time
	Latency   time.Duration
	ErrorCode string
	Error     string
	EgressIP  string
	Balance   *money.Rial
	Lines     []providers.ProviderLine
}

// Adapter resolves the account's adapter through mgr with the stored
// config and secret. Errors: ErrNotFound, ErrSecretMissing (a kind that
// needs a secret has none), ErrGatewayOnly (providers.ErrWrongProcess), or
// the build error.
func (s *Service) Adapter(ctx context.Context, mgr *providers.Manager, id string) (Record, providers.Adapter, error) {
	rec, err := s.Get(ctx, s.pool, id)
	if err != nil {
		return Record{}, nil, err
	}
	if NeedsSecret(rec.Kind) && rec.Secret == "" {
		return rec, nil, ErrSecretMissing
	}
	a, err := mgr.Get(rec.Account)
	if errors.Is(err, providers.ErrWrongProcess) {
		return rec, nil, ErrGatewayOnly
	}
	return rec, a, err
}

// sanitize keeps an adapter message short; adapters already keep secrets
// and full numbers out of providers.Error.Message.
func sanitize(msg string) string {
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

func errorFields(err error) (code, msg string) {
	pe := providers.AsError(err)
	code, msg = pe.Code, pe.Message
	if msg == "" {
		msg = string(pe.Class) + " error"
	}
	return code, sanitize(msg)
}

// Check probes the account live with its stored config and secret
// (AccountSummarizer, else HealthChecker + EgressIPReporter +
// AccountInspector), records the result (RecordCheck, and RecordBalance
// when a balance was read) and returns it. Upstream failures are reported
// in the report, not as errors.
func (s *Service) Check(ctx context.Context, mgr *providers.Manager, log *slog.Logger, id string) (CheckReport, error) {
	rec, a, err := s.Adapter(ctx, mgr, id)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrSecretMissing) || errors.Is(err, ErrGatewayOnly) {
		return CheckReport{}, err
	}
	start := s.clock.Now()
	rep := CheckReport{CheckedAt: start.UTC(), OK: true}
	if err != nil {
		if log != nil {
			log.WarnContext(ctx, "provider check: adapter build failed", "account", id, "err", err)
		}
		rep.OK, rep.ErrorCode, rep.Error = false, "build_failed", "the adapter could not be built from the stored config"
	} else {
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		fail := func(err error) {
			if rep.OK {
				rep.OK = false
				rep.ErrorCode, rep.Error = errorFields(err)
			}
		}
		if sum, ok := a.(providers.AccountSummarizer); ok {
			res, err := sum.Summary(cctx)
			if err != nil {
				fail(err)
			} else {
				b := res.Balance
				rep.Balance, rep.Lines, rep.EgressIP = &b, res.Lines, res.EgressIP
			}
		} else {
			if h, ok := a.(providers.HealthChecker); ok {
				if err := h.Health(cctx); err != nil {
					fail(err)
				}
			}
			if e, ok := a.(providers.EgressIPReporter); ok && rep.OK {
				ip, err := e.EgressIP(cctx)
				if err != nil {
					fail(err)
				}
				rep.EgressIP = ip
			}
			if in, ok := a.(providers.AccountInspector); ok && rep.OK {
				b, err := in.Balance(cctx)
				if err != nil {
					fail(err)
				} else {
					rep.Balance = &b
				}
				if rep.OK {
					ls, err := in.Lines(cctx)
					if err != nil {
						fail(err)
					}
					rep.Lines = ls
				}
			}
		}
	}
	rep.Latency = s.clock.Now().Sub(start)
	if rep.Latency < 0 {
		rep.Latency = 0
	}
	cr := CheckResult{At: rep.CheckedAt, OK: rep.OK, Error: rep.Error, EgressIP: rep.EgressIP}
	if err := s.RecordCheck(ctx, s.pool, rec.ID, cr); err != nil {
		return CheckReport{}, err
	}
	if rep.Balance != nil {
		if err := s.RecordBalance(ctx, s.pool, rec.ID, *rep.Balance, rep.CheckedAt); err != nil {
			return CheckReport{}, err
		}
	}
	return rep, nil
}

// SyncBalances reads the balance of every active account whose adapter
// can be built in this process and implements AccountInspector or
// AccountSummarizer, and records it. Per-account failures are logged and
// skipped; the first database error is returned.
func (s *Service) SyncBalances(ctx context.Context, mgr *providers.Manager, log *slog.Logger) error {
	recs, err := s.ListActive(ctx, s.pool)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		if NeedsSecret(rec.Kind) && rec.Secret == "" {
			continue
		}
		a, err := mgr.Get(rec.Account)
		if err != nil {
			if !errors.Is(err, providers.ErrWrongProcess) && log != nil {
				log.WarnContext(ctx, "balance sync: adapter", "account", rec.ID, "err", err)
			}
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		var bal money.Rial
		var berr error
		var have bool
		switch ad := a.(type) {
		case providers.AccountInspector:
			bal, berr = ad.Balance(cctx)
			have = true
		case providers.AccountSummarizer:
			var sum providers.AccountSummary
			sum, berr = ad.Summary(cctx)
			bal, have = sum.Balance, true
		}
		cancel()
		if !have {
			continue
		}
		if berr != nil {
			if log != nil {
				log.WarnContext(ctx, "balance sync: read", "account", rec.ID, "err", berr)
			}
			continue
		}
		if err := s.RecordBalance(ctx, s.pool, rec.ID, bal, s.now()); err != nil {
			return err
		}
	}
	return nil
}
