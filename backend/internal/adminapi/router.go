// Package adminapi serves the internal Admin API (/admin/v1) used by the
// admin panel. Owner: core session. Contract: backend/api/admin/*.yaml.
//
// adminapi is an edge package: it imports internal/app, so no domain
// module may import adminapi (that would be an import cycle through
// app's wire functions). Other modules contribute routes through
// app.AddAdminRoutes; they are mounted inside the authenticated group and
// inherit its session auth, CSRF protection and audit actor.
// Per-route authorization uses iam.RequirePermission and the principal
// helpers in internal/iam (contract.go), never anything from adminapi.
//
// Request pipeline for /admin/v1 (gate middleware, then the generated
// strict server for core.yaml operations):
//
//  1. session cookie → iam.Principal (iam.WithAdmin + audit actor in ctx);
//  2. body size limit (1 MiB JSON, 11 MiB for the upload operations of
//     core.yaml and for multipart requests to mounted routes registered
//     with app.AddAdminUploadRoute);
//  3. CSRF: every non-GET request carrying a valid session must send
//     X-CSRF-Token (pre-session operations are exempt) → 403 csrf_failed;
//  4. for core.yaml operations: authentication (401), password change
//     gate (403 password_change_required), x-permission (403 forbidden;
//     operations missing from opPermissions fail closed), then request
//     validation against the spec (400 invalid_json / invalid_request,
//     422 validation_failed);
//  5. other modules' routes (a.AdminMounts) require a session and a
//     completed password change; their own RequirePermission does RBAC.
package adminapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/httpx"
)

const (
	// maxJSONBody bounds JSON request bodies.
	maxJSONBody = 1 << 20
	// maxUploadFile is the largest accepted KYC document / receipt.
	maxUploadFile = 10 << 20
	// maxUploadBody bounds multipart upload requests (file + fields).
	maxUploadBody = maxUploadFile + 1<<20
)

// NewRouter builds the admin HTTP handler. It panics if the embedded spec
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

	admin := chi.NewRouter()
	admin.Use(s.gate)
	reqErr := httpx.RequestErrorHandler(s.log, maxUploadBody)
	strict := coreapi.NewStrictHandlerWithOptions(s, []coreapi.StrictMiddlewareFunc{s.strictAuthorize},
		coreapi.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  reqErr,
			ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(s.log),
		})
	coreapi.HandlerWithOptions(strict, coreapi.ChiServerOptions{
		BaseRouter:       admin,
		ErrorHandlerFunc: reqErr,
	})
	admin.Group(func(r chi.Router) {
		r.Use(s.requireSession)
		for _, m := range s.mounts {
			m.Mount(r)
		}
	})
	admin.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, s.log, httpx.NotFound("route"))
	})
	admin.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, s.log, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Title: "Method not allowed"})
	})
	root.Mount(basePath, admin)
	return root
}
