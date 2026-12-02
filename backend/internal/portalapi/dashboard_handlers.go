package portalapi

import (
	"context"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// Dashboard alert windows.
const (
	msgTemplateAlertWindow = 7 * 24 * time.Hour
	msgWebhookAlertWindow  = 24 * time.Hour
)

func msgDayStats(d messaging.DayStats) portalgen.DayStats {
	return portalgen.DayStats{Sent: d.Sent, Delivered: d.Delivered, Failed: d.Failed, Pending: d.Pending, Cost: int64(d.Cost)}
}

// msgWallet is the account's wallet for the dashboard.
func (m *messagingArea) msgWallet(ctx context.Context, tenantID string) (portalgen.Wallet, error) {
	if m.wallet != nil {
		w, err := m.wallet(ctx, tenantID)
		if err != nil {
			return portalgen.Wallet{}, err
		}
		return portalgen.Wallet{Available: int64(w.Available), Held: int64(w.Held), Currency: portalgen.WalletCurrencyIRR,
			TopupMin: int64(w.TopupMin), TopupMax: int64(w.TopupMax), LowBalance: w.LowBalance}, nil
	}
	b, err := m.ledger.Balance(ctx, m.db, tenantID)
	if err != nil {
		return portalgen.Wallet{}, err
	}
	return portalgen.Wallet{Available: int64(b.Available), Held: int64(b.Held), Currency: portalgen.WalletCurrencyIRR}, nil
}

// GetDashboard implements portalgen.StrictServerInterface: live traffic
// only; money fields need wallet.read.
func (s *Server) GetDashboard(ctx context.Context, _ portalgen.GetDashboardRequestObject) (portalgen.GetDashboardResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	d, err := s.msg.messages.Dashboard(ctx, p.TenantID, now)
	if err != nil {
		return nil, err
	}
	out := portalgen.Dashboard{Today: msgDayStats(d.Today), Yesterday: msgDayStats(d.Yesterday),
		Series: make([]portalgen.SeriesPoint, len(d.Series)), ByOperator: make([]portalgen.OperatorStats, len(d.ByOperator)),
		RecentRequests: []portalgen.MessageRequest{}, Alerts: []portalgen.DashboardAlert{},
		Wallet: nullable.NewNullNullable[portalgen.Wallet]()}
	for i, ds := range d.Series {
		out.Series[i] = portalgen.SeriesPoint{Date: openapi_types.Date{Time: ds.Day}, Sent: ds.Sent, Delivered: ds.Delivered,
			Cost: int64(ds.Cost)}
	}
	for i, o := range d.ByOperator {
		out.ByOperator[i] = portalgen.OperatorStats{Operator: portalgen.OperatorStatsOperator(o.Operator.String()), Sent: o.Sent,
			Delivered: o.Delivered}
	}
	live := true
	reqs, _, err := s.msg.messages.ListRequests(ctx, messaging.RequestFilter{TenantID: p.TenantID, Live: &live},
		messaging.Page{Limit: 5})
	if err != nil {
		return nil, err
	}
	for _, r := range reqs {
		out.RecentRequests = append(out.RecentRequests, msgToRequest(r.Request, r.StatusCounts))
	}

	// Alerts, in order of importance.
	t, err := s.msg.tenants.Get(ctx, s.msg.db, p.TenantID)
	if err != nil {
		return nil, err
	}
	switch t.KYCStatus {
	case tenant.KYCNotSubmitted:
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertKycRequired)
	case tenant.KYCChecking:
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertKycChecking)
	case tenant.KYCPending:
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertKycPending)
	case tenant.KYCRejected:
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertKycRejected)
	}
	if p.Has(customers.PermWalletRead) {
		w, err := s.msg.msgWallet(ctx, p.TenantID)
		if err != nil {
			return nil, err
		}
		out.Wallet = nullable.NewNullableWithValue(w)
		if w.LowBalance {
			out.Alerts = append(out.Alerts, portalgen.DashboardAlertLowBalance)
		}
	}
	if rejected, err := s.msg.templates.RejectedSince(ctx, s.msg.db, p.TenantID, now.Add(-msgTemplateAlertWindow)); err != nil {
		return nil, err
	} else if rejected {
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertTemplateRejected)
	}
	if me, err := s.GetMe(ctx, portalgen.GetMeRequestObject{}); err == nil {
		if m, ok := me.(portalgen.GetMe200JSONResponse); ok && !m.User.EmailVerified {
			if email, err := m.User.Email.Get(); err == nil && email != "" {
				out.Alerts = append(out.Alerts, portalgen.DashboardAlertEmailUnverified)
			}
		}
	}
	if failing, err := s.msg.messages.WebhookFailing(ctx, p.TenantID, now.Add(-msgWebhookAlertWindow)); err != nil {
		return nil, err
	} else if failing {
		out.Alerts = append(out.Alerts, portalgen.DashboardAlertWebhookFailing)
	}
	return portalgen.GetDashboard200JSONResponse(out), nil
}
