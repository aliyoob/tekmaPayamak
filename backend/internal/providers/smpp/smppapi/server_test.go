package smppapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp"
)

// TestPermissionsMatchSpec keeps Permissions in line with the
// x-permission of every operation in api/admin/smpp.yaml.
func TestPermissionsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../../../../api/admin/smpp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for path, ops := range spec.Paths {
		for method, node := range ops {
			if method == "parameters" {
				continue
			}
			var op struct {
				OperationID string `yaml:"operationId"`
				Permission  string `yaml:"x-permission"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			seen++
			goName := strings.ToUpper(op.OperationID[:1]) + op.OperationID[1:]
			p := iam.Permission(op.Permission)
			if !p.Valid() {
				t.Errorf("%s %s: x-permission %q is not an iam.Permission", method, path, op.Permission)
			}
			if Permissions[goName] != p {
				t.Errorf("%s: table has %q, spec %q", goName, Permissions[goName], p)
			}
		}
	}
	if seen != len(Permissions) {
		t.Errorf("spec has %d operations, table %d", seen, len(Permissions))
	}
}

func newHandler(t *testing.T, srv *Server) http.Handler {
	t.Helper()
	r := chi.NewRouter()
	r.Route("/admin/v1", func(r chi.Router) { Mount(srv, nil)(r) })
	return r
}

func do(t *testing.T, h http.Handler, method, path string, perms ...iam.Permission) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if perms != nil {
		req = req.WithContext(iam.WithAdmin(req.Context(), iam.AdminPrincipal{ID: "admin-1", Permissions: perms}))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestListSmppBinds(t *testing.T) {
	store := smpp.NewMemStore()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	acc := "0193b5a0-0000-7000-8000-000000000001"
	if err := store.SaveBindStatus(context.Background(), []smpp.BindStatus{
		{AccountID: acc, Role: "trx", Index: 0, Instance: "gw:1", State: smpp.StateBound, StateSince: now, UpdatedAt: now, WindowSize: 10, Accepted: 3},
		{AccountID: acc, Role: "trx", Index: 1, Instance: "gw:1", State: smpp.StateBackoff, StateSince: now, UpdatedAt: now.Add(-time.Minute),
			LastError: "dial: refused", LastErrorAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	h := newHandler(t, &Server{Store: store, Clock: clock.NewFake(now.Add(time.Second))})

	if w := do(t, h, "GET", "/admin/v1/smpp/binds"); w.Code != http.StatusUnauthorized {
		t.Fatalf("no admin: %d", w.Code)
	}
	if w := do(t, h, "GET", "/admin/v1/smpp/binds", iam.PermTenantsRead); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "providers.read") {
		t.Fatalf("no permission: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", "/admin/v1/smpp/binds?accountId=nope", iam.PermProvidersRead); w.Code != http.StatusBadRequest {
		t.Fatalf("bad uuid: %d", w.Code)
	}
	w := do(t, h, "GET", "/admin/v1/smpp/binds?accountId="+acc, iam.PermProvidersRead)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var out struct {
		Items []struct {
			Index     int     `json:"index"`
			State     string  `json:"state"`
			Stale     bool    `json:"stale"`
			LastError *string `json:"lastError"`
			Counters  struct {
				Accepted int64 `json:"accepted"`
			} `json:"counters"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.NextCursor != nil {
		t.Fatalf("%s", w.Body)
	}
	if b := out.Items[0]; b.State != "bound" || b.Stale || b.LastError != nil || b.Counters.Accepted != 3 {
		t.Fatalf("bind 0: %+v", b)
	}
	if b := out.Items[1]; b.State != "backoff" || !b.Stale || b.LastError == nil || *b.LastError != "dial: refused" {
		t.Fatalf("bind 1: %+v", b)
	}
}

func TestRebindSmppAccount(t *testing.T) {
	store := smpp.NewMemStore()
	smppAcc, fakeAcc := "0193b5a0-0000-7000-8000-000000000001", "0193b5a0-0000-7000-8000-000000000002"
	lookup := func(_ context.Context, id string) (providers.Kind, error) {
		switch id {
		case smppAcc:
			return providers.KindSMPP, nil
		case fakeAcc:
			return providers.KindFake, nil
		}
		return "", ErrAccountNotFound
	}
	h := newHandler(t, &Server{Store: store, Lookup: lookup})
	path := func(id string) string { return "/admin/v1/provider-accounts/" + id + "/smpp/rebind" }

	if w := do(t, h, "POST", path(smppAcc), iam.PermProvidersRead); w.Code != http.StatusForbidden {
		t.Fatalf("read-only admin: %d", w.Code)
	}
	if w := do(t, h, "POST", path("0193b5a0-0000-7000-8000-000000000009"), iam.PermProvidersManage); w.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "POST", path(fakeAcc), iam.PermProvidersManage); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not_smpp") {
		t.Fatalf("fake: %d %s", w.Code, w.Body)
	}
	w := do(t, h, "POST", path(smppAcc), iam.PermProvidersManage)
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), smppAcc) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	pend, _ := store.PendingRebinds(context.Background())
	if len(pend) != 1 || pend[0].AccountID != smppAcc || pend[0].RequestedBy != "admin-1" {
		t.Fatalf("%+v", pend)
	}

	failing := newHandler(t, &Server{Store: store, Lookup: func(context.Context, string) (providers.Kind, error) {
		return "", errors.New("db down")
	}})
	if w := do(t, failing, "POST", path(smppAcc), iam.PermProvidersManage); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "db down") {
		t.Fatalf("internal error leaks or wrong status: %d %s", w.Code, w.Body)
	}
}
