package adminapi

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/app"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
)

// Server implements coreapi.StrictServerInterface on top of the core
// module services. NewServer builds those services from the App's
// infrastructure (pool, secretbox, clock, provider registry/manager), so
// it does not depend on which contract implementations wireCore set.
type Server struct {
	log           *slog.Logger
	pool          *pgxpool.Pool
	clock         clock.Clock
	secureCookies bool
	// trustedProxies: X-Forwarded-For is believed only from these peers
	// (config ADMIN_TRUSTED_PROXIES).
	trustedProxies []netip.Prefix
	spec           *specRouter
	mounts         []app.AdminMount
	// uploads are the mounted routes that accept multipart uploads
	// (app.AddAdminUploadRoute).
	uploads []app.AdminUploadRoute

	iam *iam.Service

	core *coreServices
}

var _ coreapi.StrictServerInterface = (*Server)(nil)

// NewServer builds the Admin API server for a.
func NewServer(a *app.App) (*Server, error) {
	spec, err := newSpecRouter()
	if err != nil {
		return nil, err
	}
	clk := a.Clock
	if clk == nil {
		clk = clock.System{}
	}
	s := &Server{
		log:            a.Log,
		pool:           a.DB,
		clock:          clk,
		secureCookies:  a.Cfg.IsProdLike(),
		trustedProxies: a.Cfg.AdminTrustedProxies,
		spec:           spec,
		mounts:         a.AdminMounts(),
		uploads:        a.AdminUploadRoutes(),
		iam:            iam.NewService(a.DB, a.Box, clk, a.Log, iam.Config{}),
	}
	s.core = newCoreServices(a, clk)
	return s, nil
}

// IAM returns the server's iam service (tests and tools).
func (s *Server) IAM() *iam.Service { return s.iam }

func (s *Server) now() time.Time { return s.clock.Now().UTC() }

// ---------------------------------------------------------------- paging

const defaultLimit = 50

func pageLimit(l *coreapi.Limit) int {
	if l == nil || *l < 1 {
		return defaultLimit
	}
	if *l > 200 {
		return 200
	}
	return *l
}

// encodeCursor makes a module's raw cursor opaque.
func encodeCursor(raw string) *string {
	if raw == "" {
		return nil
	}
	c := base64.RawURLEncoding.EncodeToString([]byte(raw))
	return &c
}

func badCursor() *httpx.Error {
	e := httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
	e.Detail = "invalid cursor"
	return e
}

// decodeCursor reverses encodeCursor.
func decodeCursor(c *coreapi.Cursor) (string, error) {
	if c == nil || *c == "" {
		return "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(*c)
	if err != nil {
		return "", badCursor()
	}
	return string(b), nil
}

// decodeIDCursor decodes a cursor that must hold a UUID.
func decodeIDCursor(c *coreapi.Cursor) (string, error) {
	raw, err := decodeCursor(c)
	if err != nil || raw == "" {
		return raw, err
	}
	if _, err := uuid.Parse(raw); err != nil {
		return "", badCursor()
	}
	return raw, nil
}

// ---------------------------------------------------------------- small converters

func ptr[T any](v T) *T { return &v }

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func timeOrZero(p *time.Time) time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.UTC()
}

func ctxAdminID(ctx context.Context) string {
	if p := principalFrom(ctx); p != nil {
		return p.Admin.ID
	}
	return ""
}
