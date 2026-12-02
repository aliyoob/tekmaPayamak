// Package portalapi serves the customer portal API (/portal/v1) used by the
// portal web app (portal/). Owner: portal session. Contract:
// backend/api/portal/openapi.yaml (generated into portalgen).
//
// portalapi is an edge package like adminapi and publicapi: it imports
// internal/app and no domain module imports it.
//
// Request pipeline (gate, then the generated strict server):
//
//  1. session cookie tekma_portal_session → customers.Principal
//     (customers.WithPrincipal + audit actor "customer" in ctx);
//  2. body size limit (1 MiB JSON, 11 MiB for uploads);
//  3. CSRF: every non-GET request carrying a valid session must send
//     X-CSRF-Token (operations with `security: []` are exempt) → 403
//     csrf_failed;
//  4. authorization from the spec: `security: []` = public; no
//     x-permission = any session; `x-permission: session` = a session with
//     an active account (403 no_account); otherwise the role in the active
//     account must grant the permission (403 forbidden). Unknown operations
//     fail closed;
//  5. request validation against the spec (400 invalid_json /
//     invalid_request, 422 validation_failed).
//
// Tenant isolation: handlers act only on customers.PrincipalFrom(ctx).TenantID;
// ids of another account answer 404 (tested for every operation by
// isolation_test.go).
//
// Handlers are grouped by area, each in its own files (auth_*.go,
// kyc_*.go, messaging_*.go, …); area constructors (newAuthArea, …) build
// their services from the App.
package portalapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
)

const (
	// maxJSONBody bounds JSON request bodies.
	maxJSONBody = 1 << 20
	// maxUploadFile is the largest accepted upload (KYC document, receipt,
	// contacts file, ticket attachment, liveness video).
	maxUploadFile = 10 << 20
	// maxUploadBody bounds multipart requests (file + fields).
	maxUploadBody = maxUploadFile + 1<<20
)

// uploadOps are the multipart operations (Go operation names).
var uploadOps = map[string]bool{
	"UploadKycDocument":      true,
	"CompleteLiveness":       true,
	"UploadTopupReceipt":     true,
	"ImportContacts":         true,
	"UploadTicketAttachment": true,
}

// NewRouter builds the portal HTTP handler. It panics if the embedded spec
// cannot be loaded (a build defect).
func NewRouter(a *app.App) http.Handler {
	s, err := NewServer(a)
	if err != nil {
		panic(err)
	}
	return s.Handler()
}

// Handler returns the HTTP handler of s.
func (s *Server) Handler() http.Handler {
	root := chi.NewRouter()
	root.Use(httpx.StandardMiddleware(s.log)...)
	root.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	portal := chi.NewRouter()
	portal.Use(s.gate)
	reqErr := httpx.RequestErrorHandler(s.log, maxUploadBody)
	strict := portalgen.NewStrictHandlerWithOptions(s, []portalgen.StrictMiddlewareFunc{s.strictAuthorize},
		portalgen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  reqErr,
			ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(s.log),
		})
	portalgen.HandlerWithOptions(strict, portalgen.ChiServerOptions{
		BaseRouter:       portal,
		ErrorHandlerFunc: reqErr,
	})
	// Routes outside the spec (dev-only simulators, file downloads that
	// stream): each area adds its own; the gate still runs for them.
	for _, m := range s.extraRoutes {
		m(portal)
	}
	portal.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, s.log, httpx.NotFound("route"))
	})
	portal.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, s.log, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Title: "Method not allowed"})
	})
	root.Mount(basePath, portal)
	return root
}
