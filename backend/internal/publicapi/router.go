// Package publicapi serves the customer-facing Public API (/v1).
// Owner: messaging session. Contract: backend/api/public/openapi.yaml,
// generated into publicgen (strict server).
//
// publicapi is an edge package: it imports internal/app, so no domain
// module may import publicapi. NewRouter(*app.App) is messaging's single
// entry point; cmd/api calls it and never needs to change. API-key
// principal helpers live in internal/tenant (contract.go).
//
// Request pipeline under /v1: body size limit → API key authentication
// (tenant.Directory.AuthenticateAPIKey, tenant.WithAPIKey) → per-key rate
// limit (in-process token bucket, RateLimit-* headers) → generated strict
// handlers. Errors are problem+json (platform/httpx).
package publicapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/publicapi/publicgen"
)

// MaxBodyBytes bounds every request body (a 5000-recipient send is ~90 KB).
const MaxBodyBytes = 1 << 20

// NewRouter builds the public HTTP handler.
func NewRouter(a *app.App) http.Handler {
	return newRouter(a, DefaultRateLimit)
}

func newRouter(a *app.App, rl RateLimit) http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.StandardMiddleware(a.Log)...)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	svc := a.Messaging()
	r.Route("/v1", func(r chi.Router) {
		if svc == nil || a.Tenants == nil {
			r.HandleFunc("/*", func(w http.ResponseWriter, r *http.Request) {
				httpx.WriteError(w, r, a.Log, &httpx.Error{Status: http.StatusServiceUnavailable,
					Code: "unavailable", Title: "Messaging is not wired in this process"})
			})
			return
		}
		r.Use(func(next http.Handler) http.Handler { return http.MaxBytesHandler(next, MaxBodyBytes) })
		r.Use(authenticate(a.Tenants, a.Log, a.Cfg.PublicTrustedProxies))
		r.Use(recordCalls(callRecorderOf(a), a.Clock)) // API call log (portal developers page)
		r.Use(newLimiter(rl, a.Clock).middleware)
		srv := &server{app: a, svc: svc}
		reqErr := httpx.RequestErrorHandler(a.Log, MaxBodyBytes)
		strict := publicgen.NewStrictHandlerWithOptions(srv, nil, publicgen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  reqErr,
			ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(a.Log),
		})
		publicgen.HandlerWithOptions(strict, publicgen.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: reqErr})
	})
	return r
}
