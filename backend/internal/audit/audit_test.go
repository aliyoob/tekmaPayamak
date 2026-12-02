package audit

import (
	"context"
	"testing"
	"time"

	"tekmapayamak/internal/platform/dbtest"
)

func TestRedact(t *testing.T) {
	in := map[string]any{"name": "x", "Secret": "s", "nested": map[string]any{"passwordHash": "h", "list": []any{map[string]any{"token": "t", "ok": 1}}}}
	out, err := Redact(in)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	n := m["nested"].(map[string]any)
	if m["Secret"] != Redacted || n["passwordHash"] != Redacted || n["list"].([]any)[0].(map[string]any)["token"] != Redacted ||
		m["name"] != "x" || n["list"].([]any)[0].(map[string]any)["ok"].(float64) != 1 {
		t.Fatalf("redacted: %v", out)
	}
}

func TestRecordListAppendOnly(t *testing.T) {
	pool := dbtest.New(t)
	ctx := WithActor(context.Background(), Actor{Type: ActorAdmin, ID: "01900000-0000-7000-8000-000000000001", Name: "A", IP: "10.0.0.1", RequestID: "r1"})
	now := time.Now().UTC()
	for i, a := range []string{"tenant.create", "tenant.update", "line.create"} {
		if err := Record(ctx, pool, now.Add(time.Duration(i)*time.Second), Entry{Action: a, EntityType: "tenant", EntityID: "t1",
			After: map[string]any{"secret": "x", "n": i}}); err != nil {
			t.Fatal(err)
		}
	}
	items, next, err := List(ctx, pool, Filter{Action: "tenant.update"}, 10, "")
	if err != nil || len(items) != 1 || next != "" || items[0].After["secret"] != Redacted || items[0].IP != "10.0.0.1" || items[0].ActorType != ActorAdmin {
		t.Fatalf("list: %+v %q %v", items, next, err)
	}
	page, next, _ := List(ctx, pool, Filter{EntityID: "t1"}, 2, "")
	if len(page) != 2 || next == "" {
		t.Fatalf("page: %d %q", len(page), next)
	}
	rest, next, _ := List(ctx, pool, Filter{}, 2, next)
	if len(rest) != 1 || next != "" {
		t.Fatalf("rest: %d %q", len(rest), next)
	}
	if _, err := pool.Exec(ctx, `UPDATE audit_logs SET action = 'x'`); err == nil {
		t.Fatal("update allowed")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_logs`); err == nil {
		t.Fatal("delete allowed")
	}
	if a := ActorFrom(context.Background()); a.Type != ActorSystem {
		t.Fatalf("default actor %v", a)
	}
}
