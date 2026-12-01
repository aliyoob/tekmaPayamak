// Package adminapi serves the internal Admin API (/admin/v1) used by the
// admin panel. Owner: core session. Contract: backend/api/admin/*.yaml.
//
// adminapi is an edge package: it imports internal/app, so no domain
// module may import adminapi (that would be an import cycle through
// app's wire functions). Other modules contribute routes through
// app.AddAdminRoutes; they are mounted inside the authenticated group and
// inherit its session auth, CSRF protection and audit middleware.
// Per-route authorization uses iam.RequirePermission and the principal
// helpers in internal/iam (contract.go), never anything from adminapi.
package adminapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/httpx"
)

// NewRouter builds the admin HTTP handler.
func NewRouter(a *app.App) http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.StandardMiddleware(a.Log)...)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Route("/admin/v1", func(r chi.Router) {
		// TODO(core): public auth routes (login, TOTP) here, then an
		// authenticated group with session + CSRF middleware wrapping:
		r.Group(func(r chi.Router) {
			for _, m := range a.AdminMounts() {
				m.Mount(r)
			}
		})
	})
	return r
}
