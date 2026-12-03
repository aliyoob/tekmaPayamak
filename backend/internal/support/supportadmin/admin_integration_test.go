package supportadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/support"
)

type client struct {
	t    *testing.T
	base string
}

func (c client) do(method, path string, body any) (int, map[string]any, []byte) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, c.base+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	return c.send(req)
}

func (c client) send(req *http.Request) (int, map[string]any, []byte) {
	c.t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, raw
}

func (c client) upload(name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.base+"/support/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	code, out, _ := c.send(req)
	return code, out
}

func TestAdminSupportRoutes(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	tn := ids.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'acme', 'company', '989120000000', now(), now())`, tn); err != nil {
		t.Fatal(err)
	}
	var updated []lines.RequestStatus
	tickets := &support.Service{DB: pool, Clock: clk}
	reqs := &lines.RequestService{DB: pool, Clock: clk, OnUpdated: func(_ context.Context, _ pgx.Tx, _, after lines.Request) error {
		updated = append(updated, after.Status)
		return nil
	}}
	srv := &Server{Tickets: tickets, Requests: reqs, Log: slog.New(slog.DiscardHandler)}

	var perms []iam.Permission
	r := chi.NewRouter()
	r.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := iam.WithAdmin(r.Context(), iam.AdminPrincipal{ID: "01a23808-62ee-714f-86a8-bf57a36bbc7c", Name: "Admin", Permissions: perms})
				ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAdmin, ID: "01a23808-62ee-714f-86a8-bf57a36bbc7c", Name: "Admin"})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		srv.Mount(r)
	})
	ts := httptest.NewServer(r)
	defer ts.Close()
	c := client{t: t, base: ts.URL + "/admin/v1"}
	expect := func(code, want int, raw []byte, what string) {
		t.Helper()
		if code != want {
			t.Fatalf("%s: status %d, want %d: %s", what, code, want, raw)
		}
	}

	cust := support.Actor{Author: support.AuthorCustomer, ID: ids.NewString(), Name: "علی", TenantID: tn}
	d, err := tickets.Create(ctx, cust, support.CreateInput{Subject: "مشکل", Category: support.CategoryTechnical, Body: "سلام"})
	if err != nil {
		t.Fatal(err)
	}

	perms = []iam.Permission{iam.PermTenantsRead}
	code, out, raw := c.do(http.MethodGet, "/support/tickets", nil)
	expect(code, 403, raw, "list without support.manage")
	if out["code"] != "forbidden" {
		t.Fatalf("problem = %v", out)
	}
	perms = iam.PermissionsFor(iam.RoleSupport)

	code, out, raw = c.do(http.MethodGet, "/support/tickets?status=open&tenantId="+tn, nil)
	expect(code, 200, raw, "list")
	if items, _ := out["items"].([]any); len(items) != 1 {
		t.Fatalf("items = %v", out)
	}
	code, _, raw = c.do(http.MethodGet, "/support/tickets/"+ids.NewString(), nil)
	expect(code, 404, raw, "unknown ticket")

	pdf := []byte("%PDF-1.7\nhello")
	code, out = c.upload("راهنما.pdf", pdf)
	if code != 201 || out["contentType"] != "application/pdf" {
		t.Fatalf("upload = %d %v", code, out)
	}
	attID := out["id"].(string)
	code, _ = c.upload("x.html", []byte("<html>"))
	if code != 422 {
		t.Fatalf("html upload = %d", code)
	}
	code, out, raw = c.do(http.MethodPost, "/support/tickets/"+d.ID+"/messages", map[string]any{"body": "پاسخ", "attachmentIds": []string{attID}})
	expect(code, 201, raw, "reply")
	if out["status"] != "answered" {
		t.Fatalf("after reply = %v", out)
	}
	req, _ := http.NewRequest(http.MethodGet, c.base+"/support/attachments/"+attID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(body, pdf) || resp.Header.Get("Content-Type") != "application/pdf" ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download = %d %v", resp.StatusCode, resp.Header)
	}
	code, out, raw = c.do(http.MethodPost, "/support/tickets/"+d.ID+"/status", map[string]any{"status": "closed"})
	expect(code, 200, raw, "close")
	if out["status"] != "closed" {
		t.Fatalf("after close = %v", out)
	}

	// Line requests.
	lr, err := reqs.Create(ctx, tn, lines.TenantFacts{KYCLevel: 2, Company: true},
		lines.RequestInput{Kind: lines.RequestDedicated, Prefix: "1000"})
	if err != nil {
		t.Fatal(err)
	}
	code, out, raw = c.do(http.MethodGet, "/line-requests?open=true", nil)
	expect(code, 200, raw, "list line requests")
	if items, _ := out["items"].([]any); len(items) != 1 {
		t.Fatalf("line requests = %v", out)
	}
	code, out, raw = c.do(http.MethodPatch, "/line-requests/"+lr.ID, map[string]any{"status": "rejected"})
	expect(code, 422, raw, "reject without note")
	if out["code"] != "note_required" {
		t.Fatalf("problem = %v", out)
	}
	code, out, raw = c.do(http.MethodPatch, "/line-requests/"+lr.ID, map[string]any{"status": "in_review",
		"adminNote": "در حال بررسی", "checklist": []map[string]any{{"key": "company", "done": true}}})
	expect(code, 200, raw, "update")
	if out["status"] != "in_review" || out["adminNote"] != "در حال بررسی" {
		t.Fatalf("updated = %v", out)
	}
	code, out, raw = c.do(http.MethodPatch, "/line-requests/"+lr.ID, map[string]any{"adminNote": nil, "status": "approved"})
	expect(code, 200, raw, "approve")
	if out["status"] != "approved" || out["adminNote"] != nil {
		t.Fatalf("approved = %v", out)
	}
	code, out, raw = c.do(http.MethodPatch, "/line-requests/"+lr.ID, map[string]any{"status": "in_review"})
	expect(code, 409, raw, "update closed")
	if out["code"] != "request_closed" {
		t.Fatalf("problem = %v", out)
	}
	if len(updated) != 2 {
		t.Fatalf("notifications = %v", updated)
	}
}
