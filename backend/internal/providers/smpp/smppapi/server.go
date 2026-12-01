package smppapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp"
)

// StaleAfter: a bind row not refreshed for this long is reported stale
// (3 gateway status intervals).
const StaleAfter = 3 * smpp.StatusInterval

// maxBody bounds request bodies (these operations take none).
const maxBody = 1 << 16

// ErrAccountNotFound is returned by an AccountLookup for an unknown id.
var ErrAccountNotFound = errors.New("smppapi: provider account not found")

// AccountLookup returns the kind of a provider account, or
// ErrAccountNotFound. Nil means "not available" (core not wired): rebind
// requests are then accepted for any id.
type AccountLookup func(ctx context.Context, id string) (providers.Kind, error)

// Store is the part of smpp.Store the admin API uses.
type Store interface {
	ListBindStatus(ctx context.Context, accountID string) ([]smpp.BindStatus, error)
	RequestRebind(ctx context.Context, r smpp.RebindRequest) error
}

// Server implements StrictServerInterface.
type Server struct {
	Store  Store
	Lookup AccountLookup
	Clock  clock.Clock
}

var _ StrictServerInterface = (*Server)(nil)

// Permissions maps each operation (Go name) to its x-permission in
// api/admin/smpp.yaml; a test keeps them in sync. Unknown operations are
// refused (fail closed).
var Permissions = map[string]iam.Permission{
	"ListSmppBinds":     iam.PermProvidersRead,
	"RebindSmppAccount": iam.PermProvidersManage,
}

// Mount returns the route mount for app.AddAdminRoutes("smpp", …). It runs
// inside the authenticated admin group (session, CSRF, audit) and checks
// each operation's permission.
func Mount(srv *Server, log *slog.Logger) func(r chi.Router) {
	reqErr := httpx.RequestErrorHandler(log, maxBody)
	return func(r chi.Router) {
		strict := NewStrictHandlerWithOptions(srv, []StrictMiddlewareFunc{requirePermission},
			StrictHTTPServerOptions{
				RequestErrorHandlerFunc:  reqErr,
				ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(log),
			})
		HandlerWithOptions(strict, ChiServerOptions{
			BaseRouter:       r,
			ErrorHandlerFunc: reqErr,
			Middlewares:      []MiddlewareFunc{func(h http.Handler) http.Handler { return http.MaxBytesHandler(h, maxBody) }},
		})
	}
}

// requirePermission enforces Permissions with the admin from the request
// context (iam.WithAdmin, set by core's session middleware).
func requirePermission(f StrictHandlerFunc, operationID string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		p, known := Permissions[operationID]
		admin, ok := iam.AdminFrom(ctx)
		if !ok {
			return nil, httpx.Unauthorized()
		}
		if !known || !admin.Has(p) {
			e := httpx.Forbidden()
			if known {
				e.Detail = "missing permission " + string(p)
			}
			return nil, e
		}
		return f(ctx, w, r, req)
	}
}

func (s *Server) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now()
}

// ListSmppBinds implements StrictServerInterface.
func (s *Server) ListSmppBinds(ctx context.Context, req ListSmppBindsRequestObject) (ListSmppBindsResponseObject, error) {
	account := ""
	if req.Params.AccountId != nil {
		account = req.Params.AccountId.String()
	}
	rows, err := s.Store.ListBindStatus(ctx, account)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	now := s.now()
	out := ListSmppBinds200JSONResponse{Items: make([]SmppBind, 0, len(rows)), NextCursor: nullable.NewNullNullable[string]()}
	for _, b := range rows {
		id, err := uuid.Parse(b.AccountID)
		if err != nil {
			continue // not a provider account id (tests, tools)
		}
		item := SmppBind{
			AccountId:    id,
			Index:        b.Index,
			Role:         SmppBindRole(b.Role),
			Instance:     b.Instance,
			State:        SmppBindState(b.State),
			StateSince:   b.StateSince,
			LastError:    nullable.NewNullNullable[string](),
			LastErrorAt:  nullable.NewNullNullable[time.Time](),
			SmscSystemId: b.SMSCSystem,
			WindowSize:   b.WindowSize,
			InFlight:     b.InFlight,
			Counters: SmppBindCounters{
				Submitted: b.Submitted, Accepted: b.Accepted, Refused: b.Refused, Throttled: b.Throttled,
				NoResponse: b.NoResponse, Receipts: b.Receipts, Mo: b.MO, Binds: b.Binds, BindErrors: b.BindErrors,
			},
			UpdatedAt: b.UpdatedAt,
			Stale:     now.Sub(b.UpdatedAt) > StaleAfter,
		}
		if b.LastError != "" {
			item.LastError = nullable.NewNullableWithValue(b.LastError)
		}
		if !b.LastErrorAt.IsZero() {
			item.LastErrorAt = nullable.NewNullableWithValue(b.LastErrorAt)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// RebindSmppAccount implements StrictServerInterface.
func (s *Server) RebindSmppAccount(ctx context.Context, req RebindSmppAccountRequestObject) (RebindSmppAccountResponseObject, error) {
	id := req.ProviderAccountId.String()
	if s.Lookup != nil {
		kind, err := s.Lookup(ctx, id)
		switch {
		case errors.Is(err, ErrAccountNotFound):
			return nil, httpx.NotFound("provider account")
		case err != nil:
			return nil, httpx.Internal(err)
		case kind != providers.KindSMPP:
			return nil, httpx.Conflict("not_smpp", "Provider account is not an SMPP account")
		}
	}
	by := ""
	if admin, ok := iam.AdminFrom(ctx); ok {
		by = admin.ID
	}
	// Microseconds: what timestamptz stores, so DoneRebind matches it.
	r := smpp.RebindRequest{AccountID: id, RequestedAt: s.now().Truncate(time.Microsecond), RequestedBy: by}
	if err := s.Store.RequestRebind(ctx, r); err != nil {
		return nil, httpx.Internal(err)
	}
	return RebindSmppAccount202JSONResponse{AccountId: req.ProviderAccountId, RequestedAt: r.RequestedAt}, nil
}
