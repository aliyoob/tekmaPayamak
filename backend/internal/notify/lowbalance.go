package notify

import (
	"context"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
)

// LowBalanceArgs is the periodic low-balance check.
type LowBalanceArgs struct{}

// Kind implements river.JobArgs.
func (LowBalanceArgs) Kind() string { return "notify.low_balance" }

// LowBalanceWorker works LowBalanceArgs.
type LowBalanceWorker struct {
	river.WorkerDefaults[LowBalanceArgs]
	S *Service
}

// Work runs CheckLowBalances.
func (w *LowBalanceWorker) Work(ctx context.Context, _ *river.Job[LowBalanceArgs]) error {
	_, err := w.S.CheckLowBalances(ctx)
	return err
}

// CheckLowBalances tells the members who may pay for an account (Audience
// of KindLowBalance) when its available balance is below their threshold,
// at most once per account per LowBalanceCooldown. Accounts whose wallet
// never held money (no wallets row) are skipped, so a new signup is not
// warned on day one. It returns the number of accounts alerted.
//
// Balances are read from billing's wallets cache (available, the amount new
// sends may reserve).
func (s *Service) CheckLowBalances(ctx context.Context) (int, error) {
	if s.dir == nil {
		return 0, nil
	}
	watchers, err := s.dir.Watchers(ctx, s.pool, KindLowBalance)
	if err != nil {
		return 0, fmt.Errorf("notify: low balance watchers: %w", err)
	}
	byTenant := map[string][]Watcher{}
	for _, w := range watchers {
		byTenant[w.TenantID] = append(byTenant[w.TenantID], w)
	}
	if len(byTenant) == 0 {
		return 0, nil
	}
	tenantIDs := make([]string, 0, len(byTenant))
	for t := range byTenant {
		tenantIDs = append(tenantIDs, t)
	}
	sort.Strings(tenantIDs)
	now := s.now()
	rows, err := s.pool.Query(ctx, `SELECT w.tenant_id::text, w.available FROM wallets w
		WHERE w.tenant_id = ANY($1::uuid[])
		  AND NOT EXISTS (SELECT 1 FROM notify_low_balance_alerts a WHERE a.tenant_id = w.tenant_id AND a.alerted_at > $2)`,
		tenantIDs, now.Add(-s.cfg.LowBalanceCooldown))
	if err != nil {
		return 0, err
	}
	available := map[string]money.Rial{}
	for rows.Next() {
		var t string
		var a int64
		if err := rows.Scan(&t, &a); err != nil {
			rows.Close()
			return 0, err
		}
		available[t] = money.Rial(a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	alerted := 0
	for _, t := range tenantIDs {
		bal, ok := available[t]
		if !ok {
			continue
		}
		ws := byTenant[t]
		userIDs := make([]string, len(ws))
		for i, w := range ws {
			userIDs[i] = w.UserID
		}
		prefs, err := s.preferencesOf(ctx, s.pool, userIDs, t)
		if err != nil {
			return alerted, err
		}
		var below []string
		for _, u := range userIDs {
			if th := prefs[u].LowBalanceThreshold; th > 0 && bal < th {
				below = append(below, u)
			}
		}
		if len(below) == 0 {
			continue
		}
		done, err := s.alertLowBalance(ctx, t, below, bal)
		if err != nil {
			s.log.ErrorContext(ctx, "low balance alert failed", "tenant_id", t, "err", err)
			continue
		}
		if done {
			alerted++
		}
	}
	return alerted, nil
}

// alertLowBalance records the alert of tenantID (unless another run just
// did) and notifies users, in one transaction.
func (s *Service) alertLowBalance(ctx context.Context, tenantID string, users []string, bal money.Rial) (bool, error) {
	now := s.now()
	done := false
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO notify_low_balance_alerts (tenant_id, alerted_at) VALUES ($1, $2)
			ON CONFLICT (tenant_id) DO UPDATE SET alerted_at = EXCLUDED.alerted_at
			WHERE notify_low_balance_alerts.alerted_at <= $3`, tenantID, now, now.Add(-s.cfg.LowBalanceCooldown))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // alerted meanwhile
		}
		body := "موجودی قابل استفاده: " + formatToman(bal) + ". برای ادامه ارسال، کیف پول را شارژ کنید."
		for _, u := range users {
			if err := s.Notify(ctx, tx, Event{TenantID: tenantID, UserID: u, Kind: KindLowBalance,
				Title: "موجودی کیف پول کم است", Body: body, Link: "/wallet"}); err != nil {
				return err
			}
		}
		done = true
		return nil
	})
	return done, err
}

// formatToman renders a rial amount as toman with Persian digits and
// thousands separators, e.g. "۱۲٬۳۴۵ تومان".
func formatToman(r money.Rial) string {
	t := int64(r) / 10
	neg := t < 0
	if neg {
		t = -t
	}
	digits := fmt.Sprint(t)
	var out []rune
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, '٬')
		}
		out = append(out, '۰'+(d-'0'))
	}
	s := string(out) + " تومان"
	if neg {
		s = "منفی " + s
	}
	return s
}
