package adminapi

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// coreServices are the core module services the handlers use, built from
// the App's infrastructure (see NewServer).
type coreServices struct {
	cfg       config.Config
	registry  *providers.Registry
	manager   *providers.Manager
	settings  *settings.Store
	tenants   *tenant.Service
	lines     *lines.Service
	accounts  *provideraccounts.Service
	testSends *rateLimiter
	ledger    *billing.PGLedger
	wallet    *billing.Wallet
	pricing   *billing.Pricing
	templates *templates.Service

	// priceListExists checks TenantCreate/TenantUpdate.priceListId.
	priceListExists func(ctx context.Context, q db.Querier, id string) (bool, error)
}

func newCoreServices(a *app.App, clk clock.Clock) *coreServices {
	st := settings.NewStore(clk)
	c := &coreServices{
		cfg:       a.Cfg,
		registry:  a.Providers,
		manager:   a.ProviderManager,
		settings:  st,
		tenants:   tenant.NewService(a.DB, clk, st),
		lines:     lines.NewService(a.DB, clk),
		accounts:  provideraccounts.NewService(a.DB, a.Box, clk, a.Providers.CheckConfig, a.Cfg.ProviderBaseURLAllowed),
		testSends: newRateLimiter(5, 60, clk),
	}
	c.ledger = billing.NewLedger(clk)
	c.wallet = billing.NewWallet(a.DB, clk, c.ledger)
	c.pricing = billing.NewPricing(a.DB, clk, c.tenants)
	c.priceListExists = c.pricing.PriceListExists
	c.templates = templates.NewService(a.DB, clk)
	// Customer portal notifications for admin decisions (no-op until the
	// identity services are wired).
	n := a.NotifierOrNop()
	c.wallet.OnTopupDecided = func(ctx context.Context, tx pgx.Tx, t billing.Topup) error {
		return n.Notify(ctx, tx, topupDecisionEvent(t))
	}
	c.templates.OnDecided = func(ctx context.Context, tx pgx.Tx, r templates.Record) error {
		if r.TenantID == "" {
			return nil
		}
		return n.Notify(ctx, tx, templateDecisionEvent(r))
	}
	return c
}

// nullCursor is the opaque nextCursor, null on the last page.
func nullCursor(raw string) nullable.Nullable[string] {
	if c := encodeCursor(raw); c != nil {
		return nullable.NewNullableWithValue(*c)
	}
	return nullable.NewNullNullable[string]()
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
