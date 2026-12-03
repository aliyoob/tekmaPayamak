package portalapi

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"tekmapayamak/internal/platform/ids"
)

// TestContactsAPI covers the phone book operations, import/export through
// multipart and CSV, opt-out marking, and another account's ids.
func TestContactsAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000201", "Owner", "company")
	other := env.signup("09121000202", "Other", "individual")

	fields := c.must(c.do(http.MethodPut, "/contact-fields", map[string]any{"items": []any{
		map[string]any{"key": "city", "label": "شهر"}, map[string]any{"key": "code", "label": "کد مشتری"}}}), http.StatusOK)
	if len(listOf(fields, "items")) != 2 {
		t.Fatalf("fields = %v", fields)
	}
	msgStatus(t, "reserved field", c.do(http.MethodPut, "/contact-fields", map[string]any{"items": []any{
		map[string]any{"key": "name", "label": "x"}}}), http.StatusUnprocessableEntity, "validation_failed")
	vip := c.must(c.do(http.MethodPost, "/contact-groups", map[string]any{"name": "VIP"}), http.StatusCreated)
	vipID := msgID(t, vip, "id")
	msgStatus(t, "duplicate group", c.do(http.MethodPost, "/contact-groups", map[string]any{"name": "vip"}), http.StatusConflict, "group_exists")
	og := other.must(other.do(http.MethodPost, "/contact-groups", map[string]any{"name": "VIP"}), http.StatusCreated)
	ogID := msgID(t, og, "id")

	ali := c.must(c.do(http.MethodPost, "/contacts", map[string]any{"mobile": "۰۹۱۲۱۲۳۴۵۶۷", "name": "علی",
		"fields": map[string]string{"city": "تهران"}, "groupIds": []string{vipID}}), http.StatusCreated)
	aliID := msgID(t, ali, "id")
	if ali["mobile"] != "989121234567" || ali["optedOut"] != false || len(ali["groupIds"].([]any)) != 1 {
		t.Fatalf("contact = %v", ali)
	}
	msgStatus(t, "duplicate mobile", c.do(http.MethodPost, "/contacts", map[string]any{"mobile": "+989121234567"}),
		http.StatusConflict, "contact_exists")
	msgStatus(t, "landline", c.do(http.MethodPost, "/contacts", map[string]any{"mobile": "02112345678"}),
		http.StatusUnprocessableEntity, "invalid_mobile")
	msgStatus(t, "unknown field", c.do(http.MethodPost, "/contacts", map[string]any{"mobile": "09121110000",
		"fields": map[string]string{"nope": "x"}}), http.StatusUnprocessableEntity, "validation_failed")
	msgStatus(t, "another account's group", c.do(http.MethodPost, "/contacts", map[string]any{"mobile": "09121110000",
		"groupIds": []string{ogID}}), http.StatusNotFound, "not_found")

	// Import: upsert by mobile, duplicates once, issues, group.
	csv := "موبایل,نام,شهر,کد مشتری\n09121234567,علی رضایی,شیراز,C1\n09351112233,سارا,,C2\n09351112233,تکراری,,\nabc,x,,\n"
	imp := c.upload("/contacts/import", "book.csv", "text/csv", []byte(csv), map[string]string{"groupId": vipID})
	rep := c.must(imp, http.StatusOK)
	if rep["rows"] != float64(4) || rep["created"] != float64(1) || rep["updated"] != float64(1) || rep["duplicates"] != float64(1) ||
		rep["invalid"] != float64(1) || len(listOf(rep, "issues")) != 1 || listOf(rep, "issues")[0]["reason"] != "invalid_mobile" {
		t.Fatalf("import = %v", rep)
	}
	msgStatus(t, "import without a mobile column", c.upload("/contacts/import", "x.csv", "text/csv", []byte("name\nali\n"), nil),
		http.StatusUnprocessableEntity, "no_mobile_column")
	msgStatus(t, "import into another account's group", c.upload("/contacts/import", "x.csv", "text/csv", []byte(csv),
		map[string]string{"groupId": ogID}), http.StatusNotFound, "not_found")
	msgStatus(t, "import a binary", c.upload("/contacts/import", "x.bin", "application/octet-stream", []byte{0, 1, 2, 0}, nil),
		http.StatusUnprocessableEntity, "unsupported_file")
	msgStatus(t, "import without a file", c.upload("/contacts/import", "", "text/csv", nil, nil), http.StatusUnprocessableEntity, "")

	got := c.must(c.do(http.MethodGet, "/contacts/"+aliID, nil), http.StatusOK)
	if got["name"] != "علی رضایی" || got["fields"].(map[string]any)["city"] != "شیراز" || got["fields"].(map[string]any)["code"] != "C1" {
		t.Fatalf("after import = %v", got)
	}

	// Opt-out from messaging marks the contact.
	if _, err := env.app.Messaging().Messages.AddOptOut(context.Background(), env.db, c.tenantID(), "09351112233", "keyword"); err != nil {
		t.Fatal(err)
	}
	page := c.must(c.do(http.MethodGet, "/contacts?q="+url.QueryEscape("0935"), nil), http.StatusOK)
	items := listOf(page, "items")
	if page["total"] != float64(1) || len(items) != 1 || items[0]["optedOut"] != true || items[0]["name"] != "سارا" {
		t.Fatalf("search = %v", page)
	}
	saraID := msgID(t, items[0], "id")
	page = c.must(c.do(http.MethodGet, "/contacts?groupId="+vipID+"&limit=1", nil), http.StatusOK)
	next, _ := page["nextCursor"].(string)
	if page["total"] != float64(2) || len(listOf(page, "items")) != 1 || next == "" {
		t.Fatalf("group page = %v", page)
	}
	page = c.must(c.do(http.MethodGet, "/contacts?groupId="+vipID+"&limit=1&cursor="+url.QueryEscape(next), nil), http.StatusOK)
	if len(listOf(page, "items")) != 1 || page["nextCursor"] != nil {
		t.Fatalf("group page 2 = %v", page)
	}
	if gs := listOf(c.must(c.do(http.MethodGet, "/contact-groups", nil), http.StatusOK), "items"); len(gs) != 1 || gs[0]["size"] != float64(2) {
		t.Fatalf("groups = %v", gs)
	}

	// Update: name null clears it, fields and groups replace.
	upd := c.must(c.do(http.MethodPatch, "/contacts/"+aliID, map[string]any{"name": nil, "fields": map[string]string{"code": "C9"},
		"groupIds": []string{}}), http.StatusOK)
	if upd["name"] != nil || len(upd["fields"].(map[string]any)) != 1 || len(upd["groupIds"].([]any)) != 0 {
		t.Fatalf("update = %v", upd)
	}
	ren := c.must(c.do(http.MethodPatch, "/contact-groups/"+vipID, map[string]any{"name": "مشتریان ویژه"}), http.StatusOK)
	if ren["name"] != "مشتریان ویژه" || ren["size"] != float64(1) {
		t.Fatalf("rename = %v", ren)
	}

	// Export: BOM, Persian headers, the group's contacts only.
	exp := c.do(http.MethodGet, "/contacts/export?groupId="+vipID, nil)
	if exp.status != http.StatusOK || !bytes.HasPrefix(exp.body, []byte("\xef\xbb\xbfموبایل,نام,شهر,کد مشتری,گروه‌ها,انصراف\n")) ||
		!bytes.Contains(exp.body, []byte("989351112233,سارا,,C2,مشتریان ویژه,بله")) || bytes.Contains(exp.body, []byte("989121234567")) ||
		bytes.Count(exp.body, []byte("\xef\xbb\xbf")) != 1 {
		t.Fatalf("export: %d %q", exp.status, exp.body)
	}
	msgStatus(t, "export another account's group", c.do(http.MethodGet, "/contacts/export?groupId="+ogID, nil), http.StatusNotFound, "not_found")

	// Another account: 404 on ids, nothing in its lists.
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/contacts/" + aliID, nil},
		{http.MethodPatch, "/contacts/" + aliID, map[string]any{"name": "x"}},
		{http.MethodDelete, "/contacts/" + aliID, nil},
		{http.MethodPatch, "/contact-groups/" + vipID, map[string]any{"name": "x"}},
		{http.MethodDelete, "/contact-groups/" + vipID, nil},
		{http.MethodGet, "/contacts/export?groupId=" + vipID, nil},
		{http.MethodGet, "/contacts?groupId=" + vipID, nil},
	} {
		resp := other.do(r.method, r.path, r.body)
		if r.path == "/contacts?groupId="+vipID {
			if resp.status != http.StatusOK || len(listOf(resp.json(t), "items")) != 0 {
				t.Fatalf("other lists a foreign group: %d %s", resp.status, resp.body)
			}
			continue
		}
		msgStatus(t, "other "+r.method+" "+r.path, resp, http.StatusNotFound, "not_found")
	}
	if n := other.must(other.do(http.MethodPost, "/contacts/delete", map[string]any{"ids": []string{aliID, saraID}}), http.StatusOK); n["count"] != float64(0) {
		t.Fatalf("other bulk delete = %v", n)
	}
	needles := []string{aliID, saraID, vipID, "989121234567", "989351112233", "کد مشتری"}
	for _, path := range []string{"/contacts", "/contact-groups", "/contact-fields", "/contacts/export"} {
		r := other.do(http.MethodGet, path, nil)
		if r.status != http.StatusOK {
			t.Fatalf("other GET %s: %d", path, r.status)
		}
		mustContainNone(t, "other GET "+path, r.body, needles)
	}

	// Deletes.
	c.must(c.do(http.MethodDelete, "/contact-groups/"+vipID, nil), http.StatusNoContent)
	c.must(c.do(http.MethodGet, "/contacts/"+saraID, nil), http.StatusOK) // the contact stays
	c.must(c.do(http.MethodDelete, "/contacts/"+aliID, nil), http.StatusNoContent)
	msgStatus(t, "deleted contact", c.do(http.MethodGet, "/contacts/"+aliID, nil), http.StatusNotFound, "not_found")
	if n := c.must(c.do(http.MethodPost, "/contacts/delete", map[string]any{"ids": []string{saraID, ids.NewString()}}), http.StatusOK); n["count"] != float64(1) {
		t.Fatalf("bulk delete = %v", n)
	}
	if p := c.must(c.do(http.MethodGet, "/contacts", nil), http.StatusOK); p["total"] != float64(0) {
		t.Fatalf("after deletes = %v", p)
	}
	acts := authActions(t, c)
	for _, a := range []string{"contact.create", "contact.import", "contact.update", "contact.delete", "contact_group.create",
		"contact_fields.replace"} {
		if !acts[a] {
			t.Errorf("activity lacks %s (has %v)", a, strings.Join(contactsKeys(acts), ", "))
		}
	}
}

func contactsKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
