package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/support"
)

// TestWireContacts checks the services, the cleanup job and the support
// admin routes as cmd/api mounts them (behind an admin session).
func TestWireContacts(t *testing.T) {
	a := workerTestApp(t, ProcessAPI, 45*time.Second)
	key, _ := secretbox.GenerateKey()
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	a.Box = box
	ctx := context.Background()
	for _, w := range []func(context.Context) error{a.wireCore, a.wireMessaging, a.wireCustomers} {
		if err := w(ctx); err != nil {
			t.Fatal(err)
		}
	}
	periodic, workers := len(a.periodic), len(a.workerRegs)
	if err := a.wireContacts(ctx); err != nil {
		t.Fatal(err)
	}
	if len(a.periodic) != periodic+1 || len(a.workerRegs) != workers+1 {
		t.Fatalf("periodic %d→%d, workers %d→%d", periodic, len(a.periodic), workers, len(a.workerRegs))
	}
	cs := a.Contacts()
	if cs == nil || cs.Contacts == nil || cs.Tickets == nil || cs.LineRequests == nil {
		t.Fatalf("contacts services = %+v", cs)
	}

	var mount func(chi.Router)
	for _, m := range a.AdminMounts() {
		if m.Owner == "support" {
			mount = m.Mount
		}
	}
	if mount == nil {
		t.Fatal("support admin routes not mounted")
	}
	uploads := a.AdminUploadRoutes()
	if len(uploads) != 1 || !uploads[0].Matches(http.MethodPost, "/support/attachments") {
		t.Fatalf("upload routes = %+v", uploads)
	}
	tn := ids.NewString()
	if _, err := a.DB.Exec(ctx, `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'acme', 'company', '989120000000', now(), now())`, tn); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Tickets.Create(ctx, support.Actor{Author: support.AuthorCustomer, ID: ids.NewString(), Name: "x", TenantID: tn},
		support.CreateInput{Subject: "سلام", Category: support.CategoryOther, Body: "متن"}); err != nil {
		t.Fatal(err)
	}
	perms := iam.PermissionsFor(iam.RoleSupport)
	r := chi.NewRouter()
	r.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				c := iam.WithAdmin(req.Context(), iam.AdminPrincipal{ID: ids.NewString(), Name: "Support", Permissions: perms})
				c = audit.WithActor(c, audit.Actor{Type: audit.ActorAdmin, Name: "Support"})
				next.ServeHTTP(w, req.WithContext(c))
			})
		})
		mount(r)
	})
	ts := httptest.NewServer(r)
	defer ts.Close()
	for path, want := range map[string]int{"/admin/v1/support/tickets?tenantId=" + tn: 1, "/admin/v1/line-requests": 0} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(page.Items) != want {
			t.Fatalf("GET %s: %d, %d items", path, resp.StatusCode, len(page.Items))
		}
	}
	perms = []iam.Permission{iam.PermTenantsRead}
	resp, err := http.Get(ts.URL + "/admin/v1/support/tickets")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without support.manage: %d", resp.StatusCode)
	}
}
