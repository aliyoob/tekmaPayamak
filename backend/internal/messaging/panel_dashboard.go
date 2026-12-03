package messaging

import (
	"context"
	"fmt"
	"time"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// Status groups of the customer dashboard.
var (
	// failedStatuses ended without delivery.
	failedStatuses = []string{string(providers.StatusUndelivered), string(providers.StatusExpired),
		string(providers.StatusRejectedBlacklist), string(providers.StatusRejectedContent),
		string(providers.StatusRejectedSender), string(providers.StatusRejectedInvalid),
		string(providers.StatusFailedProvider), string(providers.StatusFailed)}
	// pendingStatuses are not final yet.
	pendingStatuses = []string{string(providers.StatusAccepted), string(providers.StatusDeferred),
		string(providers.StatusQueued), string(providers.StatusSubmitting), string(providers.StatusSubmitted),
		string(providers.StatusQueuedAtProvider), string(providers.StatusSentToOperator), string(providers.StatusAmbiguous)}
)

// DayStats counts one day's live messages of a tenant.
type DayStats struct {
	// Day is the Tehran calendar day (midnight UTC of that date).
	Day       time.Time
	Sent      int // messages created
	Delivered int
	Failed    int // ended without delivery (rejections included)
	Pending   int // not final yet
	// Cost is what the messages charge or hold (gross).
	Cost money.Rial
}

// OperatorStats counts live messages per operator.
type OperatorStats struct {
	Operator  msisdn.Operator
	Sent      int
	Delivered int
}

// Dashboard is the traffic summary of a tenant: live traffic only.
type Dashboard struct {
	Today, Yesterday DayStats
	// Series holds the last 30 Tehran days, oldest first (empty days
	// included).
	Series []DayStats
	// ByOperator covers the last 7 Tehran days (today included).
	ByOperator []OperatorStats
}

// DashboardDays is the length of Dashboard.Series.
const DashboardDays = 30

// tehranDay returns midnight (Tehran) of t's Tehran day, and the zone
// offset in seconds.
func tehranDay(t time.Time) (time.Time, int) {
	lt := t.In(jalali.Tehran())
	_, off := lt.Zone()
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, jalali.Tehran()), off
}

// Dashboard summarizes the tenant's live messages of the last 30 Tehran
// days as of now, in two grouped scans of messages_tenant.
func (s *Service) Dashboard(ctx context.Context, tenantID string, now time.Time) (Dashboard, error) {
	today, off := tehranDay(now)
	start := today.AddDate(0, 0, -(DashboardDays - 1))
	d := Dashboard{Series: make([]DayStats, DashboardDays), ByOperator: []OperatorStats{}}
	for i := range d.Series {
		day := start.AddDate(0, 0, i)
		d.Series[i].Day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	}
	if _, err := ids.Parse(tenantID); err != nil {
		d.Today, d.Yesterday = d.Series[DashboardDays-1], d.Series[DashboardDays-2]
		return d, nil
	}
	byDay := map[string]DayStats{}
	rows, err := s.DB.Query(ctx, `SELECT (created_at AT TIME ZONE 'UTC' + $4 * interval '1 second')::date AS day,
			count(*), count(*) FILTER (WHERE status = 'DELIVERED'), count(*) FILTER (WHERE status = ANY($5)),
			count(*) FILTER (WHERE status = ANY($6)),
			coalesce(sum(price_net + price_vat + price_levy) FILTER (WHERE charge_state IN ('held', 'captured', 'uncollected')), 0)
		FROM messages WHERE tenant_id = $1 AND live AND created_at >= $2 AND created_at < $3
		GROUP BY 1`, tenantID, start.UTC(), now.UTC().Add(time.Second), float64(off), failedStatuses, pendingStatuses)
	if err != nil {
		return Dashboard{}, fmt.Errorf("messaging: dashboard: %w", err)
	}
	for rows.Next() {
		var (
			ds   DayStats
			cost int64
		)
		if err := rows.Scan(&ds.Day, &ds.Sent, &ds.Delivered, &ds.Failed, &ds.Pending, &cost); err != nil {
			rows.Close()
			return Dashboard{}, err
		}
		ds.Cost = money.Rial(cost)
		byDay[ds.Day.Format(time.DateOnly)] = ds
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Dashboard{}, fmt.Errorf("messaging: dashboard: %w", err)
	}
	for i, ds := range d.Series {
		if got, ok := byDay[ds.Day.Format(time.DateOnly)]; ok {
			got.Day = ds.Day
			d.Series[i] = got
		}
	}
	d.Today, d.Yesterday = d.Series[DashboardDays-1], d.Series[DashboardDays-2]

	rows, err = s.DB.Query(ctx, `SELECT operator, count(*), count(*) FILTER (WHERE status = 'DELIVERED')
		FROM messages WHERE tenant_id = $1 AND live AND created_at >= $2 AND created_at < $3
		GROUP BY operator ORDER BY operator`, tenantID, today.AddDate(0, 0, -6).UTC(), now.UTC().Add(time.Second))
	if err != nil {
		return Dashboard{}, fmt.Errorf("messaging: dashboard operators: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			o  OperatorStats
			op int16
		)
		if err := rows.Scan(&op, &o.Sent, &o.Delivered); err != nil {
			return Dashboard{}, err
		}
		o.Operator = msisdn.Operator(op)
		d.ByOperator = append(d.ByOperator, o)
	}
	return d, rows.Err()
}

// WebhookFailing reports whether one of the tenant's webhook deliveries
// failed for good since the given time.
func (s *Service) WebhookFailing(ctx context.Context, tenantID string, since time.Time) (bool, error) {
	if _, err := ids.Parse(tenantID); err != nil {
		return false, nil
	}
	var failing bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM webhook_deliveries
		WHERE tenant_id = $1 AND created_at >= $2 AND status = 'failed')`, tenantID, since).Scan(&failing)
	if err != nil {
		return false, fmt.Errorf("messaging: webhook failures: %w", err)
	}
	return failing, nil
}
