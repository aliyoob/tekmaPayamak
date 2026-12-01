// Package publicapi serves the customer-facing Public API (/v1).
// Owner: messaging session. Contract: backend/api/public/*.yaml.
//
// publicapi is an edge package: it imports internal/app, so no domain
// module may import publicapi. NewRouter(*app.App) is messaging's single
// entry point; cmd/api calls it and never needs to change. API-key
// principal helpers live in internal/tenant (contract.go).
package publicapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/httpx"
)

// NewRouter builds the public HTTP handler.
func NewRouter(a *app.App) http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.StandardMiddleware(a.Log)...)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Route("/v1", func(r chi.Router) {
		// TODO(messaging): API key auth, idempotency, rate limiting, routes.
	})
	return r
}
