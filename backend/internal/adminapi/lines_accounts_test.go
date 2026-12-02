package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestProviderAccounts(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")

	kinds := root.mustStatus(root.do("GET", "/provider-accounts/kinds", nil), 200)
	placement := map[string]string{}
	for _, k := range kinds["items"].([]any) {
		m := k.(map[string]any)
		placement[m["kind"].(string)] = m["placement"].(string)
	}
	if placement["fake"] != "any_process" || placement["smpp"] != "gateway" || placement["pishgamrayan_ws"] != "any_process" {
		t.Fatalf("kinds: %v", placement)
	}

	// Validation layers: schema, adapter check, allowlist, unknown kind.
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "F1", "config": map[string]any{"kind": "fake", "maxRecipientsPerCall": -1}}); r.status != 422 {
		t.Fatalf("schema minimum: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "F1", "config": map[string]any{"kind": "fake", "autoDeliverAfter": "soon"}}); r.status != 422 || r.code(t) != "invalid_config" {
		t.Fatalf("adapter check: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "F1", "config": map[string]any{"kind": "fake", "colour": "red"}}); r.status != 400 {
		t.Fatalf("unknown key: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "P1", "config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": "https://evil.example.com"}, "secret": "tok"}); r.status != 422 || r.code(t) != "base_url_not_allowed" {
		t.Fatalf("allowlist: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "S0", "config": map[string]any{"kind": "pishgamrayan_smart"}}); r.status != 422 || r.code(t) != "unknown_kind" {
		t.Fatalf("unregistered kind: %d %s", r.status, r.body)
	}

	fk := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Fake One", "config": map[string]any{"kind": "fake", "autoDeliver": true}, "maxQps": 10}), 201)
	fid := fk["id"].(string)
	if fk["kind"] != "fake" || fk["hasSecret"] != false || fk["circuit"] != "closed" || fk["lastCheck"] != nil ||
		fk["configUpdatedAt"] != fk["createdAt"] || fk["maxQps"].(float64) != 10 || fk["config"].(map[string]any)["autoDeliver"] != true {
		t.Fatalf("fake account: %v", fk)
	}
	if r := root.do("POST", "/provider-accounts", map[string]any{"name": "Fake One", "config": map[string]any{"kind": "fake"}}); r.status != 409 || r.code(t) != "provider_account_exists" {
		t.Fatalf("dup name: %d %s", r.status, r.body)
	}
	pw := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Pishgam", "config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": "http://127.0.0.1:18084"}, "secret": "tok-1"}), 201)
	pid := pw["id"].(string)
	sm := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "SMPP", "config": map[string]any{"kind": "smpp", "host": "smsc.example", "port": 2775, "systemId": "tekma"}}), 201)
	sid := sm["id"].(string)

	ctx := context.Background()
	acc := e.srv.core.accounts
	rec, err := acc.Get(ctx, e.app.DB, pid)
	if err != nil || rec.Secret != "tok-1" || rec.Kind != providers.KindPishgamWS || rec.Version != "1" {
		t.Fatalf("store get: %+v %v", rec, err)
	}
	var stored map[string]any
	_ = json.Unmarshal(rec.Config, &stored)
	if stored["kind"] != "pishgamrayan_ws" || stored["baseUrl"] != "http://127.0.0.1:18084" {
		t.Fatalf("stored config: %s", rec.Config)
	}

	// Endpoint change needs the secret; kind must not change; name edits keep the version.
	if r := root.do("PATCH", "/provider-accounts/"+pid, map[string]any{"config": map[string]any{"kind": "pishgamrayan_ws"}}); r.status != 422 || r.code(t) != "secret_required_on_endpoint_change" {
		t.Fatalf("endpoint change: %d %s", r.status, r.body)
	}
	if r := root.do("PATCH", "/provider-accounts/"+pid, map[string]any{"config": map[string]any{"kind": "fake"}}); r.status != 422 || r.code(t) != "kind_mismatch" {
		t.Fatalf("kind change: %d %s", r.status, r.body)
	}
	e.clock.Advance(time.Second)
	renamed := root.mustStatus(root.do("PATCH", "/provider-accounts/"+pid, map[string]any{"name": "Pishgam Main", "maxConcurrency": 4, "config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": "http://127.0.0.1:18084/", "timeoutSeconds": 10}}), 200)
	if renamed["configUpdatedAt"] == pw["configUpdatedAt"] || renamed["name"] != "Pishgam Main" {
		t.Fatalf("config change must advance configUpdatedAt: %v", renamed)
	}
	rec2, _ := acc.Get(ctx, e.app.DB, pid)
	if rec2.Version == rec.Version {
		t.Fatal("version unchanged after config edit")
	}
	e.clock.Advance(time.Second)
	n2 := root.mustStatus(root.do("PATCH", "/provider-accounts/"+pid, map[string]any{"name": "Pishgam 2", "maxQps": nil}), 200)
	if n2["configUpdatedAt"] != renamed["configUpdatedAt"] || n2["maxQps"] != nil {
		t.Fatalf("name edit changed version: %v", n2)
	}
	root.mustStatus(root.do("PATCH", "/provider-accounts/"+pid, map[string]any{"config": map[string]any{"kind": "pishgamrayan_ws"}, "secret": "tok-2"}), 200)
	root.mustStatus(root.do("PUT", "/provider-accounts/"+pid+"/secret", map[string]any{"secret": "tok-3"}), 204)
	rec3, _ := acc.Get(ctx, e.app.DB, pid)
	if rec3.Secret != "tok-3" {
		t.Fatalf("secret: %q", rec3.Secret)
	}
	if r := root.do("PUT", "/provider-accounts/"+pid+"/secret", map[string]any{"secret": ""}); r.status != 422 {
		t.Fatalf("empty secret: %d", r.status)
	}

	// Runtime state never changes the version.
	before, _ := acc.Get(ctx, e.app.DB, fid)
	now := e.clock.Now()
	if err := acc.RecordCircuit(ctx, e.app.DB, fid, provideraccounts.CircuitOpen, now); err != nil {
		t.Fatal(err)
	}
	if err := acc.RecordCircuit(ctx, e.app.DB, fid, provideraccounts.CircuitClosed, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := acc.RecordCheck(ctx, e.app.DB, fid, provideraccounts.CheckResult{At: now, OK: false, Error: "timeout"}); err != nil {
		t.Fatal(err)
	}
	if err := acc.RecordBalance(ctx, e.app.DB, fid, money.Rial(5000), now); err != nil {
		t.Fatal(err)
	}
	if err := acc.RecordBalance(ctx, e.app.DB, fid, money.Rial(1), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := acc.RecordBalance(ctx, e.app.DB, "01900000-0000-7000-8000-000000000000", 1, now); !errors.Is(err, provideraccounts.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
	after, _ := acc.Get(ctx, e.app.DB, fid)
	if after.Version != before.Version || after.Circuit != provideraccounts.CircuitOpen || after.LastBalance != 5000 || after.LastCheck.Error != "timeout" {
		t.Fatalf("runtime state: %+v", after)
	}
	active, err := acc.ListActive(ctx, e.app.DB, providers.KindFake)
	if err != nil || len(active) != 1 || active[0].ID != fid {
		t.Fatalf("list active: %v %v", active, err)
	}

	// check: fake works; SMPP is gateway-only; pishgam stub has no probes.
	e.clock.Advance(time.Minute)
	chk := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/check", nil), 200)
	if chk["ok"] != true || chk["balance"].(float64) != 1_000_000_000 {
		t.Fatalf("check: %v", chk)
	}
	if r := root.do("POST", "/provider-accounts/"+sid+"/check", nil); r.status != 409 || r.code(t) != "secret_missing" {
		t.Fatalf("smpp without secret: %d %s", r.status, r.body)
	}
	root.mustStatus(root.do("PUT", "/provider-accounts/"+sid+"/secret", map[string]any{"secret": "bindpw"}), 204)
	if r := root.do("POST", "/provider-accounts/"+sid+"/check", nil); r.status != 409 || r.code(t) != "gateway_only" {
		t.Fatalf("smpp check: %d %s", r.status, r.body)
	}
	fake, _ := e.app.FakeProviders.Get(fid)
	fake.SetHealthErr(&providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount, Code: "fake.66", Message: "ip not allowed"})
	e.clock.Advance(time.Minute)
	bad := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/check", nil), 200)
	if bad["ok"] != false || bad["errorCode"] != "fake.66" {
		t.Fatalf("failing check: %v", bad)
	}
	fake.SetHealthErr(nil)
	got := root.mustStatus(root.do("GET", "/provider-accounts/"+fid, nil), 200)
	if got["lastCheck"].(map[string]any)["ok"] != false || got["lastBalance"].(float64) != 1_000_000_000 {
		t.Fatalf("after checks: %v", got)
	}
	snaps := root.mustStatus(root.do("GET", "/provider-accounts/"+fid+"/balance-snapshots?limit=1", nil), 200)
	if len(snaps["items"].([]any)) != 1 || snaps["nextCursor"] == nil {
		t.Fatalf("snapshots: %v", snaps)
	}
	snaps2 := root.mustStatus(root.do("GET", "/provider-accounts/"+fid+"/balance-snapshots?limit=5&cursor="+pathEsc(snaps["nextCursor"].(string)), nil), 200)
	if len(snaps2["items"].([]any)) != 1 {
		t.Fatalf("snapshots page 2: %v", snaps2)
	}
	if r := root.do("GET", "/provider-accounts/"+fid+"/balance-snapshots?cursor=Zm9v", nil); r.status != 400 {
		t.Fatalf("bad cursor: %d", r.status)
	}

	list := root.mustStatus(root.do("GET", "/provider-accounts?kind=fake&status=active", nil), 200)
	if len(list["items"].([]any)) != 1 {
		t.Fatalf("filtered list: %v", list)
	}
	dis := root.mustStatus(root.do("PATCH", "/provider-accounts/"+fid, map[string]any{"status": "disabled"}), 200)
	if dis["status"] != "disabled" || dis["configUpdatedAt"] == got["configUpdatedAt"] {
		t.Fatalf("disable: %v", dis)
	}
	if active, _ := acc.ListActive(ctx, e.app.DB, providers.KindFake); len(active) != 0 {
		t.Fatal("disabled account still active")
	}
	if err := acc.SyncBalances(ctx, e.app.ProviderManager, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLinesAndTestSend(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	fk := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Fake", "config": map[string]any{"kind": "fake"}}), 201)
	fid := fk["id"].(string)
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Lines Co", "type": "company", "contactMobile": "09121234567"}), 201)
	tid := tn["id"].(string)

	if r := root.do("POST", "/lines", map[string]any{"number": "3000123", "type": "sms", "class": "service", "providerAccountIds": []string{"01900000-0000-7000-8000-000000000000"}}); r.status != 422 {
		t.Fatalf("unknown account: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/lines", map[string]any{"number": "2100", "type": "voice", "class": "service", "providerAccountIds": []string{fid}, "inbound": true}); r.status != 422 {
		t.Fatalf("voice inbound: %d %s", r.status, r.body)
	}
	sms := root.mustStatus(root.do("POST", "/lines", map[string]any{"number": "3000123", "type": "sms", "class": "service", "providerAccountIds": []string{fid}}), 201)
	voice := root.mustStatus(root.do("POST", "/lines", map[string]any{"number": "2100", "type": "voice", "class": "otp", "providerAccountIds": []string{fid}}), 201)
	if sms["inbound"] != true || voice["inbound"] != false || sms["status"] != "active" || sms["tenantId"] != nil || sms["shared"] != false {
		t.Fatalf("defaults: %v %v", sms, voice)
	}
	if r := root.do("POST", "/lines", map[string]any{"number": "3000123", "type": "sms", "class": "service", "providerAccountIds": []string{fid}}); r.status != 409 || r.code(t) != "line_exists" {
		t.Fatalf("dup: %d %s", r.status, r.body)
	}
	lid := sms["id"].(string)
	if r := root.do("PATCH", "/lines/"+voice["id"].(string), map[string]any{"inbound": true}); r.status != 422 {
		t.Fatalf("voice inbound patch: %d", r.status)
	}
	upd := root.mustStatus(root.do("PATCH", "/lines/"+lid, map[string]any{"class": "advertising", "note": "promo", "expiresAt": "2099-01-01T00:00:00Z"}), 200)
	if upd["class"] != "advertising" || upd["note"] != "promo" || upd["expiresAt"] == nil {
		t.Fatalf("patch: %v", upd)
	}
	upd = root.mustStatus(root.do("PATCH", "/lines/"+lid, map[string]any{"note": nil, "expiresAt": nil}), 200)
	if upd["note"] != nil || upd["expiresAt"] != nil {
		t.Fatalf("clear: %v", upd)
	}

	// Assignment.
	if r := root.do("PUT", "/lines/"+lid+"/assignment", map[string]any{"tenantId": tid, "shared": true}); r.status != 422 || r.code(t) != "invalid_assignment" {
		t.Fatalf("both: %d %s", r.status, r.body)
	}
	if r := root.do("PUT", "/lines/"+lid+"/assignment", map[string]any{"tenantId": "01900000-0000-7000-8000-000000000000", "shared": false}); r.status != 404 {
		t.Fatalf("unknown tenant: %d", r.status)
	}
	if r := root.do("PUT", "/lines/"+lid+"/assignment", map[string]any{"shared": false}); r.status != 422 {
		t.Fatalf("missing tenantId: %d %s", r.status, r.body)
	}
	as := root.mustStatus(root.do("PUT", "/lines/"+lid+"/assignment", map[string]any{"tenantId": tid, "shared": false}), 200)
	if as["tenantId"] != tid {
		t.Fatalf("assign: %v", as)
	}

	ctx := context.Background()
	dir := e.srv.core.lines
	if l, err := dir.ResolveForTenant(ctx, e.app.DB, tid, "3000123"); err != nil || l.ID != lid {
		t.Fatalf("resolve: %v %v", l, err)
	}
	if _, err := dir.ResolveForTenant(ctx, e.app.DB, "01900000-0000-7000-8000-000000000000", "3000123"); !errors.Is(err, lines.ErrNotAllowed) {
		t.Fatalf("other tenant: %v", err)
	}
	if _, err := dir.ResolveForTenant(ctx, e.app.DB, tid, "999"); !errors.Is(err, lines.ErrNotFound) {
		t.Fatalf("unknown number: %v", err)
	}
	if l, err := dir.Default(ctx, e.app.DB, tid, lines.ClassAdvertising, lines.TypeSMS); err != nil || l.ID != lid {
		t.Fatalf("default: %v %v", l, err)
	}
	if in, err := dir.ListInbound(ctx, e.app.DB, fid); err != nil || len(in) != 1 || in[0].Number != "3000123" {
		t.Fatalf("inbound: %v %v", in, err)
	}
	root.mustStatus(root.do("PUT", "/lines/"+voice["id"].(string)+"/assignment", map[string]any{"tenantId": nil, "shared": true}), 200)
	if l, err := dir.Default(ctx, e.app.DB, tid, lines.ClassOTP, lines.TypeVoice); err != nil || l.Number != "2100" || !l.Shared {
		t.Fatalf("shared default: %v %v", l, err)
	}
	root.mustStatus(root.do("PATCH", "/lines/"+lid, map[string]any{"status": "inactive"}), 200)
	if _, err := dir.ResolveForTenant(ctx, e.app.DB, tid, "3000123"); !errors.Is(err, lines.ErrLineInactive) {
		t.Fatalf("inactive: %v", err)
	}
	if l, err := dir.ByNumber(ctx, e.app.DB, "3000123"); err != nil || l.Status != lines.StatusInactive {
		t.Fatalf("by number: %v %v", l, err)
	}
	root.mustStatus(root.do("PATCH", "/lines/"+lid, map[string]any{"status": "active"}), 200)

	// Sync from the fake: one known (already linked), one linked elsewhere, one new.
	other := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Fake 2", "config": map[string]any{"kind": "fake"}}), 201)
	root.mustStatus(root.do("POST", "/lines", map[string]any{"number": "5000", "type": "sms", "class": "service", "providerAccountIds": []any{other["id"]}}), 201)
	// Build the fake adapter so it can be scripted.
	if _, _, err := e.srv.core.accounts.Adapter(ctx, e.app.ProviderManager, fid); err != nil {
		t.Fatal(err)
	}
	fake, _ := e.app.FakeProviders.Get(fid)
	fake.SetLines([]providers.ProviderLine{{Number: "3000123", Type: providers.LineSMS}, {Number: "5000", Type: providers.LineSMS}, {Number: "9999", Type: providers.LineVoice}})
	dry := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/sync-lines", map[string]any{"defaultClass": "service", "dryRun": true}), 200)
	if len(dry["created"].([]any)) != 1 || len(dry["linked"].([]any)) != 1 || len(dry["missing"].([]any)) != 1 || dry["unchanged"].(float64) != 1 ||
		dry["created"].([]any)[0].(map[string]any)["lineId"] != nil {
		t.Fatalf("dry run: %v", dry)
	}
	res := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/sync-lines", map[string]any{"defaultClass": "service"}), 200)
	created := res["created"].([]any)[0].(map[string]any)
	if created["number"] != "9999" || created["type"] != "voice" || created["lineId"] == nil {
		t.Fatalf("sync: %v", res)
	}
	nl := root.mustStatus(root.do("GET", "/lines/"+created["lineId"].(string), nil), 200)
	if nl["status"] != "inactive" || nl["inbound"] != false {
		t.Fatalf("synced line: %v", nl)
	}
	l5 := root.mustStatus(root.do("GET", "/lines?q=500", nil), 200)
	if ids := l5["items"].([]any)[0].(map[string]any)["providerAccountIds"].([]any); len(ids) != 2 {
		t.Fatalf("linked line: %v", l5)
	}
	byAcc := root.mustStatus(root.do("GET", "/lines?providerAccountId="+fid+"&type=sms&class=service&status=active&tenantId="+tid, nil), 200)
	if len(byAcc["items"].([]any)) != 0 {
		t.Fatalf("filter: %v", byAcc)
	}
	pg := root.mustStatus(root.do("GET", "/lines?limit=2", nil), 200)
	if len(pg["items"].([]any)) != 2 || pg["nextCursor"] == nil {
		t.Fatalf("page: %v", pg)
	}

	// Settings, then a test send to a team number.
	st := root.mustStatus(root.do("GET", "/settings", nil), 200)
	if st["defaultMaxTps"].(float64) != 50 || len(st["alertMobiles"].([]any)) != 0 || st["requireAdminTotp"] != false {
		t.Fatalf("default settings: %v", st)
	}
	if r := root.do("PUT", "/settings", map[string]any{"advertisingWindow": map[string]any{"start": 480, "end": 1500}, "defaultDailyMessageLimit": 10, "defaultMaxTps": 5, "blockLinksOnAdvertising": true, "requireAdminTotp": false, "alertMobiles": []string{}}); r.status != 422 {
		t.Fatalf("bad window: %d", r.status)
	}
	if r := root.do("PUT", "/settings", map[string]any{"advertisingWindow": map[string]any{"start": 480, "end": 1320}, "defaultDailyMessageLimit": 10, "defaultMaxTps": 5, "blockLinksOnAdvertising": true, "requireAdminTotp": false, "alertMobiles": []string{"123"}}); r.status != 422 {
		t.Fatalf("bad mobile: %d", r.status)
	}
	put := root.mustStatus(root.do("PUT", "/settings", map[string]any{"advertisingWindow": map[string]any{"start": 480, "end": 1320},
		"defaultDailyMessageLimit": 10, "defaultMaxTps": 5, "blockLinksOnAdvertising": true, "requireAdminTotp": false, "alertMobiles": []string{"0912 000 1111", "989120001111"}}), 200)
	if am := put["alertMobiles"].([]any); len(am) != 1 || am[0] != "989120001111" {
		t.Fatalf("settings: %v", put)
	}
	stv, err := e.srv.core.settings.Get(ctx, e.app.DB)
	if err != nil || stv.DefaultMaxTPS != 5 || !stv.BlockLinksOnAdvertising {
		t.Fatalf("reader: %+v %v", stv, err)
	}
	dt, _ := e.srv.core.tenants.Get(ctx, e.app.DB, tid)
	if dt.MaxTPS != 5 || dt.DailyMessageLimit != 10 {
		t.Fatalf("tenant defaults follow settings: %+v", dt)
	}

	if r := root.do("POST", "/provider-accounts/"+fid+"/test-send", map[string]any{"recipient": "09129999999", "body": "hi"}); r.status != 422 || r.code(t) != "recipient_not_allowed" {
		t.Fatalf("not a team number: %d %s", r.status, r.body)
	}
	ok := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/test-send", map[string]any{"recipient": "09120001111", "body": "سلام تست"}), 200)
	if ok["accepted"] != true || ok["status"] != "SUBMITTED" || ok["sender"] != "3000123" || ok["batchRef"] == nil {
		t.Fatalf("test send: %v", ok)
	}
	fake.Reject("989120001111", providers.StatusRejectedBlacklist)
	rej := root.mustStatus(root.do("POST", "/provider-accounts/"+fid+"/test-send", map[string]any{"recipient": "989120001111", "body": "x", "sender": "5000"}), 200)
	if rej["accepted"] != false || rej["status"] != "REJECTED_BLACKLIST" || rej["errorClass"] != "permanent" || rej["errorScope"] == nil || rej["sender"] != "5000" {
		t.Fatalf("rejected send: %v", rej)
	}
	for range 3 {
		root.do("POST", "/provider-accounts/"+fid+"/test-send", map[string]any{"recipient": "989120001111", "body": "x"})
	}
	if r := root.do("POST", "/provider-accounts/"+fid+"/test-send", map[string]any{"recipient": "989120001111", "body": "x"}); r.status != 429 || r.header.Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d", r.status)
	}
}
