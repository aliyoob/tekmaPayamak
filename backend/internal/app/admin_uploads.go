package app

import (
	"strings"
	"sync"
)

// AdminUploadRoute is a route mounted with AddAdminRoutes that accepts a
// multipart upload: the Admin API gate lets its multipart requests carry
// up to the upload limit (a 10 MiB file plus fields) instead of the 1 MiB
// JSON limit of every other route outside core.yaml.
type AdminUploadRoute struct {
	// Method is the HTTP method, e.g. http.MethodPost.
	Method string
	// Pattern is the chi pattern relative to /admin/v1, as mounted, e.g.
	// "/support/attachments" or "/kyc/cases/{caseId}/documents". A
	// {param} segment matches any one non-empty path segment.
	Pattern string
}

// Matches reports whether a request with method and path (relative to
// /admin/v1) is this route.
func (u AdminUploadRoute) Matches(method, path string) bool {
	if !strings.EqualFold(u.Method, method) {
		return false
	}
	want := strings.Split(strings.Trim(u.Pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	if len(want) != len(got) {
		return false
	}
	for i, w := range want {
		if strings.HasPrefix(w, "{") && strings.HasSuffix(w, "}") {
			if got[i] == "" {
				return false
			}
			continue
		}
		if w != got[i] {
			return false
		}
	}
	return true
}

type adminUploads struct {
	mu     sync.Mutex
	routes []AdminUploadRoute
}

var adminUploadsByApp sync.Map // *App → *adminUploads

// AddAdminUploadRoute marks a route the module mounts with AddAdminRoutes
// as a multipart upload (see AdminUploadRoute). Call it during wiring next
// to AddAdminRoutes; the handler still bounds what it reads itself.
func (a *App) AddAdminUploadRoute(method, pattern string) {
	v, loaded := adminUploadsByApp.LoadOrStore(a, &adminUploads{})
	if !loaded {
		a.OnClose(func() { adminUploadsByApp.Delete(a) })
	}
	u := v.(*adminUploads)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.routes = append(u.routes, AdminUploadRoute{Method: strings.ToUpper(method), Pattern: pattern})
}

// AdminUploadRoutes returns the routes registered with AddAdminUploadRoute.
func (a *App) AdminUploadRoutes() []AdminUploadRoute {
	v, ok := adminUploadsByApp.Load(a)
	if !ok {
		return nil
	}
	u := v.(*adminUploads)
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]AdminUploadRoute(nil), u.routes...)
}
