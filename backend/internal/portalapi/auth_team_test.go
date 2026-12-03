package portalapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
)

// authActions returns the actions of the account activity log.
func authActions(t *testing.T, c *portalClient) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, e := range listOf(c.must(c.do(http.MethodGet, "/account/activity?limit=200", nil), http.StatusOK), "items") {
		out[e["action"].(string)] = true
	}
	return out
}

func TestAuthTeam(t *testing.T) {
	env := newPortalEnv(t)
	owner := env.signup("09121000060", "Owner", "company")
	invitee := env.signup("09121000061", "Invitee", "individual")
	outsider := env.signup("09121000062", "Outsider", "individual")
	ownerID := owner.me["user"].(map[string]any)["id"].(string)
	inviteeID := invitee.me["user"].(map[string]any)["id"].(string)

	// Invite: validation, then the invitee sees it in Me and by SMS.
	if r := owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "02188776655", "role": "sender"}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "invalid_mobile" {
		t.Fatalf("landline invite: %d %s", r.status, r.body)
	}
	if r := owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000061", "role": "owner"}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("owner invite: %d %s", r.status, r.body)
	}
	if r := owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000060", "role": "admin"}); r.status != http.StatusConflict ||
		r.code() != "already_member" {
		t.Fatalf("invite a member: %d %s", r.status, r.body)
	}
	inv := owner.must(owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "+989121000061", "role": "admin"}), http.StatusCreated)
	if inv["mobile"] != "989121000061" || inv["role"] != "admin" || inv["invitedBy"] != "Owner" {
		t.Fatalf("invitation = %v", inv)
	}
	if r := owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000061", "role": "viewer"}); r.status != http.StatusConflict ||
		r.code() != "already_invited" {
		t.Fatalf("invite twice: %d %s", r.status, r.body)
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/invitations", nil), http.StatusOK), "items"); len(items) != 1 {
		t.Fatalf("invitations = %v", items)
	}
	sms := listOf(env.newClient().must(env.newClient().do(http.MethodGet, "/_dev/outbox?mobile=09121000061", nil), http.StatusOK), "items")
	if len(sms) == 0 || sms[0]["channel"] != "sms" {
		t.Fatalf("invitation sms = %v", sms)
	}
	me := invitee.must(invitee.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	pending := listOf(me, "invitations")
	if len(pending) != 1 || pending[0]["accountName"] != "Owner" || pending[0]["role"] != "admin" {
		t.Fatalf("pending = %v", pending)
	}
	// Only the addressee may accept.
	if r := outsider.do(http.MethodPost, "/auth/invitations/"+inv["id"].(string)+"/accept", nil); r.status != http.StatusNotFound {
		t.Fatalf("outsider accept: %d", r.status)
	}
	me = invitee.must(invitee.do(http.MethodPost, "/auth/invitations/"+inv["id"].(string)+"/accept", nil), http.StatusOK)
	if me["account"].(map[string]any)["id"] != owner.tenantID() || me["role"] != "admin" || len(listOf(me, "accounts")) != 2 ||
		len(listOf(me, "invitations")) != 0 {
		t.Fatalf("after accept = %v", me)
	}
	invitee.remember(me)
	if r := invitee.do(http.MethodPost, "/auth/invitations/"+inv["id"].(string)+"/accept", nil); r.status != http.StatusNotFound {
		t.Fatalf("accept twice: %d", r.status)
	}

	// Members: owner first; role rules.
	members := listOf(owner.must(owner.do(http.MethodGet, "/members", nil), http.StatusOK), "items")
	if len(members) != 2 || members[0]["role"] != "owner" || members[0]["isYou"] != true || members[1]["userId"] != inviteeID {
		t.Fatalf("members = %v", members)
	}
	if r := invitee.do(http.MethodPatch, "/members/"+ownerID, map[string]any{"role": "viewer"}); r.status != http.StatusConflict ||
		r.code() != "owner_immutable" {
		t.Fatalf("change the owner: %d %s", r.status, r.body)
	}
	if r := invitee.do(http.MethodPatch, "/members/"+inviteeID, map[string]any{"role": "viewer"}); r.status != http.StatusConflict ||
		r.code() != "self_change" {
		t.Fatalf("self change: %d %s", r.status, r.body)
	}
	if r := invitee.do(http.MethodDelete, "/members/"+ownerID, nil); r.status != http.StatusConflict || r.code() != "owner_immutable" {
		t.Fatalf("remove the owner: %d %s", r.status, r.body)
	}
	m := owner.must(owner.do(http.MethodPatch, "/members/"+inviteeID, map[string]any{"role": "finance"}), http.StatusOK)
	if m["role"] != "finance" || m["isYou"] != false {
		t.Fatalf("updated = %v", m)
	}
	// The new role applies at once: finance may not manage the team.
	if r := invitee.do(http.MethodGet, "/invitations", nil); r.status != http.StatusForbidden || r.code() != "forbidden" {
		t.Fatalf("finance lists invitations: %d %s", r.status, r.body)
	}
	invitee.must(invitee.do(http.MethodGet, "/members", nil), http.StatusOK)

	// Another account's member or invitation is not found.
	outsiderID := outsider.me["user"].(map[string]any)["id"].(string)
	if r := owner.do(http.MethodPatch, "/members/"+outsiderID, map[string]any{"role": "viewer"}); r.status != http.StatusNotFound {
		t.Fatalf("foreign member update: %d", r.status)
	}
	if r := owner.do(http.MethodDelete, "/members/"+outsiderID, nil); r.status != http.StatusNotFound {
		t.Fatalf("foreign member remove: %d", r.status)
	}
	foreign := outsider.must(outsider.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000069", "role": "viewer"}), http.StatusCreated)
	if r := owner.do(http.MethodDelete, "/invitations/"+foreign["id"].(string), nil); r.status != http.StatusNotFound {
		t.Fatalf("foreign invitation revoke: %d", r.status)
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/invitations", nil), http.StatusOK), "items"); len(items) != 0 {
		t.Fatalf("owner sees foreign invitations: %v", items)
	}
	outsider.must(outsider.do(http.MethodDelete, "/invitations/"+foreign["id"].(string), nil), http.StatusNoContent)
	if r := outsider.do(http.MethodDelete, "/invitations/"+foreign["id"].(string), nil); r.status != http.StatusNotFound {
		t.Fatalf("revoke twice: %d", r.status)
	}

	// Decline an invitation.
	inv2 := outsider.must(outsider.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000061", "role": "viewer"}), http.StatusCreated)
	invitee.must(invitee.do(http.MethodPost, "/auth/invitations/"+inv2["id"].(string)+"/decline", nil), http.StatusNoContent)
	if r := invitee.do(http.MethodPost, "/auth/invitations/"+inv2["id"].(string)+"/accept", nil); r.status != http.StatusNotFound {
		t.Fatalf("accept a declined invitation: %d", r.status)
	}

	// Removing a member ends their session in the account (it moves to no
	// account; the user still has their own).
	owner.must(owner.do(http.MethodDelete, "/members/"+inviteeID, nil), http.StatusNoContent)
	if r := invitee.do(http.MethodGet, "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("removed member's session: %d", r.status)
	}

	// The owner's account switch and activity log.
	owner.must(owner.do(http.MethodPost, "/auth/switch-account", map[string]any{"accountId": owner.tenantID()}), http.StatusOK)
	acts := authActions(t, owner)
	for _, a := range []string{"customer.signup", "member.invite", "invitation.accept", "member.update", "member.remove", "auth.switch_account"} {
		if !acts[a] {
			t.Errorf("activity lacks %s: %v", a, acts)
		}
	}
	if authActions(t, outsider)["invitation.accept"] {
		t.Error("another account's activity leaks")
	}

	// Account rename.
	acc := owner.must(owner.do(http.MethodPatch, "/account", map[string]any{"name": "  Tekma Ltd  "}), http.StatusOK)
	if acc["name"] != "Tekma Ltd" {
		t.Fatalf("renamed = %v", acc)
	}
	if r := owner.do(http.MethodPatch, "/account", map[string]any{"name": "  x "}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("short name: %d", r.status)
	}
	owner.must(owner.do(http.MethodGet, "/account", nil), http.StatusOK)
}

func TestAuthNotifications(t *testing.T) {
	env := newPortalEnv(t)
	owner := env.signup("09121000070", "Owner", "individual")
	other := env.signup("09121000071", "Other", "individual")

	// Events for the account's payers and for another account.
	notifier := env.app.NotifierOrNop()
	ctx := context.Background()
	for _, e := range []notify.Event{
		{TenantID: owner.tenantID(), Kind: notify.KindTopupApproved, Title: "شارژ تأیید شد", Body: "۱۰۰ تومان", Link: "/wallet"},
		{TenantID: owner.tenantID(), Kind: notify.KindKYCVerified, Title: "احراز تأیید شد", Link: "/kyc"},
		{TenantID: other.tenantID(), Kind: notify.KindKYCRejected, Title: "رد شد"},
	} {
		if err := db.WithTx(ctx, env.db, func(tx pgx.Tx) error { return notifier.Notify(ctx, tx, e) }); err != nil {
			t.Fatal(err)
		}
	}
	page := owner.must(owner.do(http.MethodGet, "/notifications", nil), http.StatusOK)
	items := listOf(page, "items")
	if page["unread"] != float64(2) || len(items) != 2 || items[0]["kind"] != "kyc_verified" || items[0]["readAt"] != nil ||
		items[0]["body"] != nil || items[1]["link"] != "/wallet" {
		t.Fatalf("page = %v", page)
	}
	// Default preferences: money and KYC by SMS (the owner has no verified email).
	sms := listOf(owner.must(owner.do(http.MethodGet, "/_dev/outbox?mobile=09121000070", nil), http.StatusOK), "items")
	if len(sms) < 3 { // two notifications + the signup code
		t.Fatalf("outbox = %v", sms)
	}
	owner.must(owner.do(http.MethodPost, "/notifications/read", map[string]any{"ids": []string{items[1]["id"].(string)}}), http.StatusNoContent)
	page = owner.must(owner.do(http.MethodGet, "/notifications?unread=true", nil), http.StatusOK)
	if page["unread"] != float64(1) || len(listOf(page, "items")) != 1 {
		t.Fatalf("after one read = %v", page)
	}
	// Another account's notification ids are ignored.
	otherItems := listOf(other.must(other.do(http.MethodGet, "/notifications", nil), http.StatusOK), "items")
	owner.must(owner.do(http.MethodPost, "/notifications/read", map[string]any{"ids": []string{otherItems[0]["id"].(string)}}), http.StatusNoContent)
	if p := other.must(other.do(http.MethodGet, "/notifications", nil), http.StatusOK); p["unread"] != float64(1) {
		t.Fatalf("other's unread = %v", p["unread"])
	}
	owner.must(owner.do(http.MethodPost, "/notifications/read", map[string]any{}), http.StatusNoContent)
	if p := owner.must(owner.do(http.MethodGet, "/notifications", nil), http.StatusOK); p["unread"] != float64(0) {
		t.Fatalf("after read all = %v", p["unread"])
	}

	// Preferences.
	prefs := owner.must(owner.do(http.MethodGet, "/notification-preferences", nil), http.StatusOK)
	if prefs["kyc"].(map[string]any)["sms"] != true || prefs["loginAlert"].(map[string]any)["sms"] != false ||
		prefs["lowBalanceThreshold"] != float64(1_000_000) {
		t.Fatalf("defaults = %v", prefs)
	}
	off := map[string]any{"sms": false, "email": false}
	saved := owner.must(owner.do(http.MethodPut, "/notification-preferences", map[string]any{"lowBalance": off, "kyc": off,
		"templates": off, "webhooks": off, "tickets": off, "loginAlert": map[string]any{"sms": true, "email": false},
		"lowBalanceThreshold": 50_000}), http.StatusOK)
	if saved["loginAlert"].(map[string]any)["sms"] != true || saved["lowBalanceThreshold"] != float64(50_000) {
		t.Fatalf("saved = %v", saved)
	}
	got := owner.must(owner.do(http.MethodGet, "/notification-preferences", nil), http.StatusOK)
	if got["kyc"].(map[string]any)["sms"] != false || got["lowBalanceThreshold"] != float64(50_000) {
		t.Fatalf("reloaded = %v", got)
	}
	if p := other.must(other.do(http.MethodGet, "/notification-preferences", nil), http.StatusOK); p["kyc"].(map[string]any)["sms"] != true {
		t.Fatalf("other's preferences changed: %v", p)
	}
	// With SMS off, a KYC event stays in the panel.
	before := len(listOf(owner.must(owner.do(http.MethodGet, "/_dev/outbox?mobile=09121000070", nil), http.StatusOK), "items"))
	if err := db.WithTx(ctx, env.db, func(tx pgx.Tx) error {
		return notifier.Notify(ctx, tx, notify.Event{TenantID: owner.tenantID(), Kind: notify.KindKYCPending, Title: "در انتظار بازبینی"})
	}); err != nil {
		t.Fatal(err)
	}
	if after := len(listOf(owner.must(owner.do(http.MethodGet, "/_dev/outbox?mobile=09121000070", nil), http.StatusOK), "items")); after != before {
		t.Fatalf("sms sent with sms off: %d → %d", before, after)
	}

	// A login from a new device is notified to the user (in the panel; by
	// SMS now that loginAlert.sms is on).
	c := env.newClient()
	req, _ := http.NewRequest(http.MethodPost, env.http.URL+basePath+"/auth/login", authJSON(map[string]any{"mobile": "09121000070",
		"password": authPassword}))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "a-new-browser/1.0")
	c.must(c.send(req), http.StatusOK)
	items = listOf(owner.must(owner.do(http.MethodGet, "/notifications?unread=true", nil), http.StatusOK), "items")
	if len(items) == 0 || items[0]["kind"] != "login_new_device" {
		t.Fatalf("login alert = %v", items)
	}
}
