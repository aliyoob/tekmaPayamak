package adminapi

import (
	"context"
	"errors"
	"testing"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/templates"
)

func TestParamCount(t *testing.T) {
	for body, want := range map[string]int{"no params": 0, "code {0}": 1, "{1} and {0} and {0}": 2, "{0}{1}{2}": 3} {
		if n, err := templates.ParamCount(body); err != nil || n != want {
			t.Errorf("%q: %d %v", body, n, err)
		}
	}
	for _, body := range []string{"{1}", "{0} {2}", "{01}"} {
		if _, err := templates.ParamCount(body); !errors.Is(err, templates.ErrInvalidPlaceholders) {
			t.Errorf("%q accepted", body)
		}
	}
}

func TestTemplates(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "OTP Co", "type": "company", "contactMobile": "09121234567"}), 201)
	tid := tn["id"].(string)
	fk := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Fake", "config": map[string]any{"kind": "fake"}}), 201)
	fid := fk["id"].(string)

	if r := root.do("POST", "/templates", map[string]any{"tenantId": tid, "kind": "otp", "body": "code {1}"}); r.status != 422 || r.code(t) != "invalid_placeholders" {
		t.Fatalf("placeholders: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/templates", map[string]any{"tenantId": "01900000-0000-7000-8000-000000000000", "kind": "otp", "body": "x"}); r.status != 404 {
		t.Fatalf("unknown tenant: %d", r.status)
	}
	tpl := root.mustStatus(root.do("POST", "/templates", map[string]any{"tenantId": tid, "kind": "otp", "title": "login", "body": "کد ورود شما: {0} ({1})"}), 201)
	id := tpl["id"].(string)
	if tpl["paramCount"].(float64) != 2 || tpl["status"] != "pending" || len(tpl["providerRefs"].([]any)) != 0 {
		t.Fatalf("created: %v", tpl)
	}
	if r := root.do("PUT", "/templates/"+id+"/provider-refs/"+fid, map[string]any{"externalId": "1234"}); r.status != 409 || r.code(t) != "template_not_approved" {
		t.Fatalf("ref before approval: %d %s", r.status, r.body)
	}
	comp := e.bootstrapAdmin("comp@example.com", iam.RoleCompliance)
	if r := comp.do("POST", "/templates", map[string]any{"tenantId": tid, "kind": "text", "body": "hi"}); r.status != 403 {
		t.Fatalf("compliance creating: %d", r.status)
	}
	if r := comp.do("POST", "/templates/"+id+"/decision", map[string]any{"decision": "reject"}); r.status != 422 || r.code(t) != "note_required" {
		t.Fatalf("reject without note: %d %s", r.status, r.body)
	}
	ok := comp.mustStatus(comp.do("POST", "/templates/"+id+"/decision", map[string]any{"decision": "approve"}), 200)
	if ok["status"] != "approved" || ok["reviewedBy"] != comp.id {
		t.Fatalf("approved: %v", ok)
	}
	if r := comp.do("POST", "/templates/"+id+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "already_decided" {
		t.Fatalf("twice: %d %s", r.status, r.body)
	}
	if r := comp.do("PUT", "/templates/"+id+"/provider-refs/01900000-0000-7000-8000-000000000000", map[string]any{"externalId": "1"}); r.status != 404 {
		t.Fatalf("unknown account: %d", r.status)
	}
	withRef := comp.mustStatus(comp.do("PUT", "/templates/"+id+"/provider-refs/"+fid, map[string]any{"externalId": "1234"}), 200)
	refs := withRef["providerRefs"].([]any)
	if len(refs) != 1 || refs[0].(map[string]any)["externalId"] != "1234" {
		t.Fatalf("ref: %v", withRef)
	}
	comp.mustStatus(comp.do("PUT", "/templates/"+id+"/provider-refs/"+fid, map[string]any{"externalId": "5678"}), 200)

	ctx := context.Background()
	dir := e.srv.core.templates
	got, err := dir.Get(ctx, e.app.DB, tid, id)
	if err != nil || got.CheckParams([]string{"1234", "x"}) != nil || !errors.Is(got.CheckParams([]string{"1"}), templates.ErrParamCount) {
		t.Fatalf("directory get: %+v %v", got, err)
	}
	if _, err := dir.Get(ctx, e.app.DB, "01900000-0000-7000-8000-000000000000", id); !errors.Is(err, templates.ErrNotFound) {
		t.Fatalf("other tenant: %v", err)
	}
	if ref, err := dir.ProviderRef(ctx, e.app.DB, id, fid); err != nil || ref != "5678" {
		t.Fatalf("provider ref: %q %v", ref, err)
	}
	comp.mustStatus(comp.do("DELETE", "/templates/"+id+"/provider-refs/"+fid, nil), 200)
	if _, err := dir.ProviderRef(ctx, e.app.DB, id, fid); !errors.Is(err, templates.ErrNoProviderRef) {
		t.Fatalf("after delete: %v", err)
	}
	if r := comp.do("DELETE", "/templates/"+id+"/provider-refs/"+fid, nil); r.status != 404 {
		t.Fatalf("delete twice: %d", r.status)
	}

	rej := root.mustStatus(root.do("POST", "/templates", map[string]any{"tenantId": tid, "kind": "text", "body": "promo"}), 201)
	rr := comp.mustStatus(comp.do("POST", "/templates/"+rej["id"].(string)+"/decision", map[string]any{"decision": "reject", "note": "contains a link"}), 200)
	if rr["rejectReason"] != "contains a link" || rr["status"] != "rejected" {
		t.Fatalf("rejected: %v", rr)
	}
	q := comp.mustStatus(comp.do("GET", "/templates?status=pending&tenantId="+tid, nil), 200)
	if len(q["items"].([]any)) != 0 {
		t.Fatalf("pending queue: %v", q)
	}
	all := comp.mustStatus(comp.do("GET", "/templates?limit=1", nil), 200)
	if len(all["items"].([]any)) != 1 || all["nextCursor"] == nil {
		t.Fatalf("page: %v", all)
	}
	one := comp.mustStatus(comp.do("GET", "/templates/"+id, nil), 200)
	if one["id"] != id {
		t.Fatalf("get: %v", one)
	}
}
