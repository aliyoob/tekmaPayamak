package portalapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"tekmapayamak/internal/adminapi"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
)

// supportAdmin is an Admin API session of a support admin on env's App.
type supportAdmin struct {
	t    *testing.T
	base string
	hc   *http.Client
	csrf string
}

func (a *supportAdmin) send(req *http.Request) (int, map[string]any) {
	a.t.Helper()
	if a.csrf != "" {
		req.Header.Set(adminapi.CSRFHeader, a.csrf)
	}
	res, err := a.hc.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func (a *supportAdmin) do(method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, a.base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	return a.send(req)
}

// newSupportAdmin serves the real Admin API router of env's App and logs in
// a new admin with the support role (temporary password changed first).
func newSupportAdmin(env *portalEnv) *supportAdmin {
	t := env.t
	t.Helper()
	ts := httptest.NewServer(adminapi.NewRouter(env.app))
	t.Cleanup(ts.Close)
	svc := iam.NewService(env.app.DB, env.app.Box, env.app.Clock, env.app.Log, iam.Config{})
	ctx := audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorSystem, Name: "test"})
	_, temp, err := svc.CreateAdmin(ctx, iam.CreateAdminInput{Name: "پشتیبان", Email: "support@tekma.test",
		Roles: []iam.Role{iam.RoleSupport}}, "")
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	jar, _ := cookiejar.New(nil)
	a := &supportAdmin{t: t, base: ts.URL + "/admin/v1", hc: &http.Client{Jar: jar}}
	code, out := a.do(http.MethodPost, "/auth/login", map[string]any{"identifier": "support@tekma.test", "password": temp.Password})
	me, _ := out["me"].(map[string]any)
	if code != http.StatusOK || out["next"] != "done" || me == nil {
		t.Fatalf("admin login: %d %v", code, out)
	}
	a.csrf, _ = me["csrfToken"].(string)
	if code, out := a.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": temp.Password,
		"newPassword": "Bahar-Narenj-1405#x"}); code != http.StatusNoContent {
		t.Fatalf("change password: %d %v", code, out)
	}
	return a
}

// TestSupportAdminThroughRouter answers a customer's ticket through the
// real Admin API router with a 2 MB staff attachment (an upload route of a
// mounted module), which the customer then downloads from the portal.
func TestSupportAdminThroughRouter(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000601", "علی", "individual")
	adm := newSupportAdmin(env)
	tk := c.must(c.do(http.MethodPost, "/tickets", map[string]any{"subject": "فاکتور", "category": "billing", "body": "فاکتور ماه قبل"}),
		http.StatusCreated)
	tkID := msgID(t, tk, "id")

	if code, out := adm.do(http.MethodGet, "/support/tickets?status=open", nil); code != http.StatusOK || len(listOf(out, "items")) != 1 {
		t.Fatalf("ticket queue: %d %v", code, out)
	}
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 2<<20)...)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "invoice.pdf")
	_, _ = fw.Write(pdf)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, adm.base+"/support/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	code, att := adm.send(req)
	if code != http.StatusCreated || att["size"] != float64(len(pdf)) || att["contentType"] != "application/pdf" {
		t.Fatalf("2 MB staff upload: %d %v", code, att)
	}
	code, d := adm.do(http.MethodPost, "/support/tickets/"+tkID+"/messages", map[string]any{"body": "فاکتور پیوست شد",
		"attachmentIds": []string{att["id"].(string)}})
	if code != http.StatusCreated || d["status"] != "answered" {
		t.Fatalf("staff answer: %d %v", code, d)
	}
	got := c.must(c.do(http.MethodGet, "/tickets/"+tkID, nil), http.StatusOK)
	msgs := listOf(got, "messages")
	if got["status"] != "answered" || len(msgs) != 2 || len(msgs[1]["attachments"].([]any)) != 1 {
		t.Fatalf("customer view: %v", got)
	}
	dl := c.do(http.MethodGet, "/tickets/attachments/"+att["id"].(string), nil)
	if dl.status != http.StatusOK || !bytes.Equal(dl.body, pdf) {
		t.Fatalf("customer download: %d (%d bytes)", dl.status, len(dl.body))
	}
	// The customer was told (in-panel notification).
	ns := listOf(c.must(c.do(http.MethodGet, "/notifications", nil), http.StatusOK), "items")
	found := false
	for _, n := range ns {
		found = found || n["kind"] == "ticket_answered"
	}
	if !found {
		t.Fatalf("notifications = %v", ns)
	}
	if code, out := adm.do(http.MethodPost, "/support/tickets/"+tkID+"/status", map[string]any{"status": "closed"}); code != http.StatusOK ||
		out["status"] != "closed" {
		t.Fatalf("close: %d %v", code, out)
	}
}
