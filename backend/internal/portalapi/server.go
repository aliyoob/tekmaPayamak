package portalapi

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
)

// Server implements portalgen.StrictServerInterface. Its handlers live in
// the area files; each area constructor builds its services from the App.
type Server struct {
	log           *slog.Logger
	pool          *pgxpool.Pool
	clock         clock.Clock
	cfg           config.Config
	secureCookies bool
	// trustedProxies: X-Forwarded-For is believed only from these peers
	// (PORTAL_TRUSTED_PROXIES).
	trustedProxies []netip.Prefix
	spec           *specRouter
	access         map[string]access

	// sessions resolves the session cookie; set by newAuthArea.
	sessions customers.SessionAuthenticator
	// extraRoutes are mounted under /portal/v1 next to the spec routes
	// (areas append during construction).
	extraRoutes []func(r chi.Router)

	auth *authArea      // auth, account, team, notifications, developers
	kyc  *kycArea       // kyc, wallet
	msg  *messagingArea // messaging, lines, dashboard, contacts, support
}

var _ portalgen.StrictServerInterface = (*Server)(nil)

// NewServer builds the portal API server for a.
func NewServer(a *app.App) (*Server, error) {
	spec, err := newSpecRouter()
	if err != nil {
		return nil, err
	}
	rules, err := accessRules(spec.doc)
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
		cfg:            a.Cfg,
		secureCookies:  a.Cfg.IsProdLike(),
		trustedProxies: a.Cfg.PortalTrustedProxies,
		spec:           spec,
		access:         rules,
	}
	if s.auth, err = newAuthArea(s, a); err != nil {
		return nil, err
	}
	if s.kyc, err = newKycArea(s, a); err != nil {
		return nil, err
	}
	if s.msg, err = newMessagingArea(s, a); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return nil, errors.New("portalapi: no session authenticator (newAuthArea must set Server.sessions)")
	}
	return s, nil
}

func (s *Server) now() time.Time { return s.clock.Now().UTC() }

// errNotImplemented answers operations whose area is not built yet.
var errNotImplemented = &httpx.Error{Status: http.StatusNotImplemented, Code: "not_implemented", Title: "Not implemented"}

// ---------------------------------------------------------------- paging

const defaultLimit = 50

// pageLimit applies the spec's default and bounds to a limit parameter.
func pageLimit(l *int) int {
	if l == nil || *l < 1 {
		return defaultLimit
	}
	if *l > 200 {
		return 200
	}
	return *l
}

// encodeCursor makes a module's raw cursor opaque (nil on the last page).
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
func decodeCursor(c *string) (string, error) {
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
func decodeIDCursor(c *string) (string, error) {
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

// strOrNil is nil for "".
func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// timeOrNil is nil for the zero time.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// parseUUID parses a path or body id; a malformed id is a 404 (it cannot
// name a resource of the account).
func parseUUID(id string) (uuid.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, httpx.NotFound("resource")
	}
	return u, nil
}
