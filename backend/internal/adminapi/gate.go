package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/httpx"
)

// SessionCookie is the admin session cookie (core.yaml securitySchemes).
const SessionCookie = "tekma_admin_session"

// CSRFHeader carries Me.csrfToken on non-GET requests.
const CSRFHeader = "X-CSRF-Token"

// reqInfo is per-request state the strict handlers need beyond their
// request objects: the response writer (cookies, Retry-After), the client
// IP and the session.
type reqInfo struct {
	w         http.ResponseWriter
	r         *http.Request
	ip        string
	principal *iam.Principal
}

type reqInfoKey struct{}

func reqInfoFrom(ctx context.Context) *reqInfo {
	if ri, ok := ctx.Value(reqInfoKey{}).(*reqInfo); ok {
		return ri
	}
	return &reqInfo{}
}

// principalFrom returns the session principal of ctx, or nil.
func principalFrom(ctx context.Context) *iam.Principal { return reqInfoFrom(ctx).principal }

// clientIP is the client address (httpx.ClientIP): the TCP peer, or the
// X-Forwarded-For client when the peer is one of ADMIN_TRUSTED_PROXIES
// (the admin panel's Next proxy and the TLS proxy in front of it). It
// feeds the login throttle, admin_sessions.ip, login challenges and audit
// logs. "" when the peer address cannot be parsed.
func (s *Server) clientIP(r *http.Request) string {
	if a := httpx.ClientIP(r, s.trustedProxies); a.IsValid() {
		return a.String()
	}
	return ""
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// goOpName is the generated Go name of an operationId.
func goOpName(operationID string) string {
	if operationID == "" {
		return ""
	}
	return strings.ToUpper(operationID[:1]) + operationID[1:]
}

func passwordChangeRequired() *httpx.Error {
	return &httpx.Error{Status: http.StatusForbidden, Code: "password_change_required", Title: "Password change required",
		Detail: "change the temporary password with POST /auth/password first"}
}

// authorize checks session, password-change gate and permission of op.
func authorize(op string, p *iam.Principal) *httpx.Error {
	if publicOps[op] {
		return nil
	}
	if p == nil {
		return httpx.Unauthorized()
	}
	if sessionOps[op] {
		return nil
	}
	if p.Session.MustChangePassword {
		return passwordChangeRequired()
	}
	perm, ok := opPermissions[op]
	if !ok {
		e := httpx.Forbidden()
		e.Detail = "operation not permitted"
		return e
	}
	if !p.AdminPrincipal().Has(perm) {
		e := httpx.Forbidden()
		e.Detail = "missing permission " + string(perm)
		return e
	}
	return nil
}

// gate is the /admin/v1 middleware: session, body limit, CSRF,
// authorization and spec validation (see the package doc).
func (s *Server) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := &reqInfo{w: w, ip: s.clientIP(r)}
		ctx := context.WithValue(r.Context(), reqInfoKey{}, info)
		actor := audit.Actor{Type: audit.ActorSystem, IP: info.ip, RequestID: httpx.RequestID(ctx)}
		if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
			p, err := s.iam.Authenticate(ctx, c.Value)
			switch {
			case err == nil:
				info.principal = &p
				actor = audit.Actor{Type: audit.ActorAdmin, ID: p.Admin.ID, Name: p.Admin.Name, IP: info.ip, RequestID: actor.RequestID}
				ctx = iam.WithAdmin(ctx, p.AdminPrincipal())
			case errors.Is(err, iam.ErrSessionInvalid):
			default:
				httpx.WriteError(w, r, s.log, httpx.Internal(err))
				return
			}
		}
		ctx = audit.WithActor(ctx, actor)
		r = r.WithContext(ctx)
		info.r = r

		route, params := s.spec.find(r)
		op := ""
		if route != nil {
			op = goOpName(route.Operation.OperationID)
		}
		limit := int64(maxJSONBody)
		if uploadOps[op] || (route == nil && s.mountedUpload(r)) {
			limit = maxUploadBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)

		if !safeMethod(r.Method) && info.principal != nil && !publicOps[op] &&
			!iam.CheckCSRF(info.principal.Session, r.Header.Get(CSRFHeader)) {
			e := httpx.Forbidden()
			e.Code, e.Title, e.Detail = "csrf_failed", "CSRF token missing or invalid", "send "+CSRFHeader+" from /auth/me"
			httpx.WriteError(w, r, s.log, e)
			return
		}
		if route == nil {
			next.ServeHTTP(w, r)
			return
		}
		if e := authorize(op, info.principal); e != nil {
			httpx.WriteError(w, r, s.log, e)
			return
		}
		multipart := strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/")
		var body []byte
		if route.Operation.RequestBody != nil && !multipart {
			var raw json.RawMessage
			if err := httpx.DecodeJSON(w, r, &raw, limit); err != nil {
				httpx.WriteError(w, r, s.log, err)
				return
			}
			body = raw
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		if e := s.spec.validate(ctx, r, route, params, body, multipart); e != nil {
			httpx.WriteError(w, r, s.log, e)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// mountedUpload reports whether r is a multipart request to a mounted
// route registered with app.AddAdminUploadRoute.
func (s *Server) mountedUpload(r *http.Request) bool {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		return false
	}
	rel, ok := strings.CutPrefix(r.URL.Path, basePath)
	if !ok {
		return false
	}
	for _, u := range s.uploads {
		if u.Matches(r.Method, rel) {
			return true
		}
	}
	return false
}

// strictAuthorize repeats the authorization of gate inside the generated
// strict handler, keyed by the Go operation name (defense in depth).
func (s *Server) strictAuthorize(f coreapi.StrictHandlerFunc, operationID string) coreapi.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if e := authorize(operationID, principalFrom(ctx)); e != nil {
			return nil, e
		}
		return f(ctx, w, r, request)
	}
}

// requireSession guards other modules' admin routes.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r.Context())
		if p == nil {
			httpx.WriteError(w, r, s.log, httpx.Unauthorized())
			return
		}
		if p.Session.MustChangePassword {
			httpx.WriteError(w, r, s.log, passwordChangeRequired())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tooManyAttempts sets Retry-After and returns 429 code.
func tooManyAttempts(ctx context.Context, code string, d time.Duration) *httpx.Error {
	secs := int((d + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	if w := reqInfoFrom(ctx).w; w != nil {
		w.Header().Set("Retry-After", strconv.Itoa(secs))
	}
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: code, Title: "Too many attempts",
		Detail: "retry after " + strconv.Itoa(secs) + " seconds"}
}

// setSessionCookie writes the session cookie (or clears it when token is
// empty).
func (s *Server) setSessionCookie(ctx context.Context, token string, expires time.Time) {
	w := reqInfoFrom(ctx).w
	if w == nil {
		return
	}
	c := &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     basePath,
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteStrictMode,
	}
	if token == "" {
		c.MaxAge = -1
		c.Expires = time.Unix(0, 0)
	} else {
		c.Expires = expires
	}
	http.SetCookie(w, c)
}
