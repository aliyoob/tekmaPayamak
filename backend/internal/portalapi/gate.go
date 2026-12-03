package portalapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/platform/httpx"
)

// SessionCookie is the portal session cookie (openapi.yaml securitySchemes).
const SessionCookie = "tekma_portal_session"

// CSRFHeader carries Me.csrfToken on non-GET requests.
const CSRFHeader = "X-CSRF-Token"

// access is the authorization rule of one operation, read from the spec.
type access struct {
	// public: `security: []` (no session needed; CSRF exempt).
	public bool
	// perm: "" = any session (the /auth/* operations), customers.PermSession
	// = a session with an active account, else a customers.Permission.
	perm string
}

// accessRules reads every operation's rule from the spec, keyed by Go
// operation name. It fails on an x-permission value that is not a
// customers.Permission (or "session"), so a typo cannot open an operation.
func accessRules(doc *openapi3.T) (map[string]access, error) {
	out := map[string]access{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			a := access{public: op.Security != nil && len(*op.Security) == 0}
			if raw, ok := op.Extensions["x-permission"]; ok {
				p, err := extString(raw)
				if err != nil {
					return nil, fmt.Errorf("portalapi: %s: x-permission: %w", op.OperationID, err)
				}
				if p != customers.PermSession && !customers.Permission(p).Valid() {
					return nil, fmt.Errorf("portalapi: %s: unknown x-permission %q", op.OperationID, p)
				}
				a.perm = p
			}
			out[goOpName(op.OperationID)] = a
		}
	}
	return out, nil
}

func extString(v any) (string, error) {
	switch t := v.(type) {
	case string:
		return t, nil
	case json.RawMessage:
		var s string
		err := json.Unmarshal(t, &s)
		return s, err
	}
	return "", fmt.Errorf("not a string: %T", v)
}

// reqInfo is per-request state the strict handlers need beyond their
// request objects: the response writer (cookies, Retry-After, file
// downloads), the client IP, the user agent and the session.
type reqInfo struct {
	w         http.ResponseWriter
	r         *http.Request
	ip        string
	userAgent string
	auth      *customers.Authenticated
	// token is the raw session cookie value (logout, revokeSession).
	token string
}

type reqInfoKey struct{}

func reqInfoFrom(ctx context.Context) *reqInfo {
	if ri, ok := ctx.Value(reqInfoKey{}).(*reqInfo); ok {
		return ri
	}
	return &reqInfo{}
}

// principalFrom returns the session principal of ctx, or nil.
func principalFrom(ctx context.Context) *customers.Principal {
	if a := reqInfoFrom(ctx).auth; a != nil {
		return &a.Principal
	}
	return nil
}

// tenantOf returns the active account of the request. The gate guarantees
// it is set for every operation with an x-permission.
func tenantOf(ctx context.Context) string {
	if p := principalFrom(ctx); p != nil {
		return p.TenantID
	}
	return ""
}

// clientIP is the client address (httpx.ClientIP with
// PORTAL_TRUSTED_PROXIES); "" when the peer cannot be parsed.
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

func noAccount() *httpx.Error {
	e := httpx.Forbidden()
	e.Code, e.Title, e.Detail = "no_account", "No active account", "the user belongs to no customer account"
	return e
}

// authorize checks the session and permission of op.
func (s *Server) authorize(op string, auth *customers.Authenticated) *httpx.Error {
	rule, ok := s.access[op]
	if !ok {
		e := httpx.Forbidden()
		e.Detail = "operation not permitted"
		return e
	}
	if rule.public {
		return nil
	}
	if auth == nil {
		return httpx.Unauthorized()
	}
	switch rule.perm {
	case "":
		return nil
	case customers.PermSession:
		if auth.Principal.TenantID == "" {
			return noAccount()
		}
		return nil
	}
	if auth.Principal.TenantID == "" {
		return noAccount()
	}
	if !auth.Principal.Has(customers.Permission(rule.perm)) {
		e := httpx.Forbidden()
		e.Detail = "missing permission " + rule.perm
		return e
	}
	return nil
}

// gate is the /portal/v1 middleware: session, body limit, CSRF,
// authorization and spec validation (see the package doc).
func (s *Server) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := &reqInfo{w: w, ip: s.clientIP(r), userAgent: truncate(r.UserAgent(), 300)}
		ctx := context.WithValue(r.Context(), reqInfoKey{}, info)
		actor := audit.Actor{Type: audit.ActorSystem, IP: info.ip, RequestID: httpx.RequestID(ctx)}
		if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
			a, err := s.sessions.Authenticate(ctx, c.Value)
			switch {
			case err == nil:
				info.auth = &a
				info.token = c.Value
				p := a.Principal
				actor = audit.Actor{Type: audit.ActorCustomer, ID: p.UserID, Name: p.UserName, IP: info.ip,
					RequestID: actor.RequestID, TenantID: p.TenantID}
				ctx = customers.WithPrincipal(ctx, p)
			case errors.Is(err, customers.ErrSessionInvalid):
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
		if uploadOps[op] {
			limit = maxUploadBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)

		public := route != nil && s.access[op].public
		if !safeMethod(r.Method) && info.auth != nil && !public && !checkCSRF(info.auth.CSRFToken, r.Header.Get(CSRFHeader)) {
			e := httpx.Forbidden()
			e.Code, e.Title, e.Detail = "csrf_failed", "CSRF token missing or invalid", "send "+CSRFHeader+" from /auth/me"
			httpx.WriteError(w, r, s.log, e)
			return
		}
		if route == nil {
			next.ServeHTTP(w, r)
			return
		}
		if e := s.authorize(op, info.auth); e != nil {
			httpx.WriteError(w, r, s.log, e)
			return
		}
		multipart := strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/")
		var body []byte
		if route.Operation.RequestBody != nil && !multipart && (route.Operation.RequestBody.Value.Required || r.ContentLength != 0) {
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

func checkCSRF(want, got string) bool {
	return want != "" && got != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// strictAuthorize repeats the authorization of gate inside the generated
// strict handler, keyed by the Go operation name (defense in depth).
func (s *Server) strictAuthorize(f func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error), operationID string) func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if e := s.authorize(operationID, reqInfoFrom(ctx).auth); e != nil {
			return nil, e
		}
		return f(ctx, w, r, request)
	}
}

// requireSession guards routes outside the spec that need a session with
// an active account.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r.Context())
		if p == nil {
			httpx.WriteError(w, r, s.log, httpx.Unauthorized())
			return
		}
		if p.TenantID == "" {
			httpx.WriteError(w, r, s.log, noAccount())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tooMany sets Retry-After and returns a 429 problem with code.
func tooMany(ctx context.Context, code string, d time.Duration) *httpx.Error {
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
// empty). expires zero = a browser-session cookie.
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
	} else if !expires.IsZero() {
		c.Expires = expires
	}
	http.SetCookie(w, c)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
