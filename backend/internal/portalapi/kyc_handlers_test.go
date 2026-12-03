package portalapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/portalapi/portalgen"
)

var (
	kycJPEG = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
	kycWebM = []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01webm")
)

// kycRunChecks runs the waiting kyc.check jobs of an account (River
// workers do not run in the API process).
func kycRunChecks(t *testing.T, env *portalEnv, tenantID string) {
	t.Helper()
	ctx := context.Background()
	rows, err := env.db.Query(ctx, `SELECT id::text FROM kyc_subjects WHERE tenant_id = $1 AND status = 'checking'`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Fatal("no KYC subject is checking")
	}
	for _, id := range ids {
		if err := env.app.KYC().KYC.RunCheck(ctx, id, false); err != nil {
			t.Fatalf("RunCheck: %v", err)
		}
	}
}

// kycStep returns the status of a step of a KycState.
func kycStep(st map[string]any, key string, level float64) string {
	for _, s := range listOf(st, "steps") {
		if s["key"] == key && s["level"] == level {
			v, _ := s["status"].(string)
			return v
		}
	}
	return ""
}

// kycLevel1 signs up and verifies level 1 through the API.
func kycLevel1(t *testing.T, env *portalEnv, mobile, accountType, code string) *portalClient {
	t.Helper()
	c := env.signup(mobile, "کاربر آزمایشی", accountType)
	c.must(c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": code, "birthDate": "1370/05/20",
		"postalCode": "1234567890", "consent": true}), http.StatusAccepted)
	kycRunChecks(t, env, c.tenantID())
	st := c.must(c.do(http.MethodGet, "/kyc", nil), http.StatusOK)
	if st["level"] != 1.0 || st["status"] != "verified" {
		t.Fatalf("level 1 failed: %v", st)
	}
	return c
}

func TestKycPersonFlowAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000301", "مریم احمدی", "individual")

	st := c.must(c.do(http.MethodGet, "/kyc", nil), http.StatusOK)
	if st["level"] != 0.0 || st["status"] != "not_submitted" || st["accountType"] != "individual" || st["attemptsLeft"] != 3.0 ||
		kycStep(st, "mobile", 0) != "done" || kycStep(st, "identity", 1) != "current" || st["person"] != nil {
		t.Fatalf("initial state = %v", st)
	}
	addr := c.must(c.do(http.MethodPost, "/kyc/postal-lookup", map[string]any{"postalCode": "1234567890"}), http.StatusOK)
	if addr["postalCode"] != "1234567890" || addr["province"] == "" || addr["line"] == "" {
		t.Fatalf("address = %v", addr)
	}
	if r := c.do(http.MethodPost, "/kyc/postal-lookup", map[string]any{"postalCode": "0123456789"}); r.status != 422 || r.code() != "postal_invalid" {
		t.Fatalf("invalid postal: %d %s", r.status, r.body)
	}
	for _, tc := range []struct {
		body map[string]any
		code string
	}{
		{map[string]any{"nationalCode": "0012345678", "birthDate": "1370/05/20", "postalCode": "1234567890", "consent": true}, "invalid_national_code"},
		{map[string]any{"nationalCode": "0012345679", "birthDate": "1371/12/30", "postalCode": "1234567890", "consent": true}, "invalid_birth_date"},
		{map[string]any{"nationalCode": "0012345679", "birthDate": "1395/05/20", "postalCode": "1234567890", "consent": true}, "under_age"},
		{map[string]any{"nationalCode": "0012345679", "birthDate": "1370/05/20", "postalCode": "1234567890", "consent": false}, "validation_failed"},
		{map[string]any{"nationalCode": "0012345679", "birthDate": "1370-05-20", "postalCode": "1234567890", "consent": true}, "validation_failed"},
	} {
		if r := c.do(http.MethodPost, "/kyc/person", tc.body); r.status != 422 || r.code() != tc.code {
			t.Fatalf("%v: %d %s", tc.body, r.status, r.body)
		}
	}
	// 1370 is a leap year: Esfand 30 exists.
	st = c.must(c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": "0012345679", "birthDate": "1370/12/30",
		"postalCode": "1234567890", "consent": true}), http.StatusAccepted)
	if st["status"] != "checking" || kycStep(st, "identity", 1) != "waiting" || st["attemptsLeft"] != 2.0 {
		t.Fatalf("checking state = %v", st)
	}
	kycRunChecks(t, env, c.tenantID())
	st = c.must(c.do(http.MethodGet, "/kyc", nil), http.StatusOK)
	person := st["person"].(map[string]any)
	if st["level"] != 1.0 || st["status"] != "verified" || person["nationalCodeMasked"] != "00******79" || person["fullName"] == nil ||
		person["birthDate"] != "1370/12/30" || st["address"] == nil || kycStep(st, "identity", 1) != "done" {
		t.Fatalf("verified state = %v", st)
	}
	if r := c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": "0012345679", "birthDate": "1370/05/20",
		"postalCode": "1234567890", "consent": true}); r.status != http.StatusConflict || r.code() != "kyc_already_verified" {
		t.Fatalf("submit after verified: %d %s", r.status, r.body)
	}
	me := c.must(c.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	if acc := me["account"].(map[string]any); acc["kycLevel"] != 1.0 || acc["status"] != "active" || acc["legalName"] == nil {
		t.Fatalf("account after level 1 = %v", acc)
	}

	// Level 2: liveness then the commitment signed with the SMS code.
	sess := c.must(c.do(http.MethodPost, "/kyc/liveness/sessions", nil), http.StatusCreated)
	if sess["status"] != "started" || sess["phrase"] == "" {
		t.Fatalf("session = %v", sess)
	}
	if r := c.upload("/kyc/liveness/sessions/"+sess["id"].(string), "v.pdf", "application/pdf", []byte("%PDF-1.4"), nil); r.status != 422 ||
		r.code() != "unsupported_file" {
		t.Fatalf("pdf as liveness: %d %s", r.status, r.body)
	}
	done := c.must(c.upload("/kyc/liveness/sessions/"+sess["id"].(string), "v.webm", "video/webm", kycWebM, nil), http.StatusOK)
	if done["status"] != "passed" {
		t.Fatalf("liveness = %v", done)
	}
	if r := c.upload("/kyc/liveness/sessions/"+sess["id"].(string), "v.webm", "video/webm", kycWebM, nil); r.status != 409 ||
		r.code() != "liveness_completed" {
		t.Fatalf("complete twice: %d %s", r.status, r.body)
	}
	com := c.must(c.do(http.MethodGet, "/kyc/commitment", nil), http.StatusOK)
	if com["version"] == "" || !strings.Contains(com["text"].(string), "تعهد") || com["signedAt"] != nil {
		t.Fatalf("commitment = %v", com)
	}
	ch := c.must(c.do(http.MethodPost, "/kyc/commitment", nil), http.StatusAccepted)
	if ch["codeLength"] != 5.0 || ch["challengeId"] == "" {
		t.Fatalf("challenge = %v", ch)
	}
	code := env.outboxCode("09121000301")
	wrong := "00000"
	if code == wrong {
		wrong = "11111"
	}
	if r := c.do(http.MethodPost, "/kyc/commitment", map[string]any{"challengeId": ch["challengeId"], "code": wrong}); r.status != 401 ||
		r.code() != "invalid_code" {
		t.Fatalf("wrong code: %d %s", r.status, r.body)
	}
	st = c.must(c.do(http.MethodPost, "/kyc/commitment", map[string]any{"challengeId": ch["challengeId"], "code": code}), http.StatusOK)
	if st["level"] != 2.0 || st["commitmentSigned"] != true || st["livenessPassed"] != true {
		t.Fatalf("after commitment = %v", st)
	}
	if r := c.do(http.MethodPost, "/kyc/commitment", nil); r.status != 409 || r.code() != "commitment_signed" {
		t.Fatalf("sign twice: %d %s", r.status, r.body)
	}
	if r := c.do(http.MethodPost, "/kyc/submit", nil); r.status != 409 || r.code() != "kyc_already_verified" {
		t.Fatalf("submit at level 2: %d %s", r.status, r.body)
	}
	if r := c.upload("/kyc/documents", "c.jpg", "image/jpeg", kycJPEG, map[string]string{"type": "national_card"}); r.status != 409 ||
		r.code() != "kyc_already_verified" {
		t.Fatalf("upload at level 2: %d %s", r.status, r.body)
	}
}

func TestKycManualPathAndIsolationAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000311", "رضا کریمی", "individual")
	other := kycLevel1(t, env, "09121000312", "individual", "0023456787")

	// Birth day 13: Shahkar mismatch → manual path.
	c.must(c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": "0034567895", "birthDate": "1370/05/13",
		"postalCode": "1234567890", "consent": true}), http.StatusAccepted)
	if r := c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": "0034567895", "birthDate": "1370/05/13",
		"postalCode": "1234567890", "consent": true}); r.status != 409 || r.code() != "kyc_in_progress" {
		t.Fatalf("while checking: %d %s", r.status, r.body)
	}
	kycRunChecks(t, env, c.tenantID())
	st := c.must(c.do(http.MethodGet, "/kyc", nil), http.StatusOK)
	if st["status"] != "pending" || st["rejection"] != "shahkar_mismatch" || kycStep(st, "documents", 1) != "current" {
		t.Fatalf("mismatch state = %v", st)
	}
	r := c.do(http.MethodPost, "/kyc/submit", nil)
	if r.status != 409 || r.code() != "kyc_incomplete" || !strings.Contains(string(r.body), "documents.national_card") {
		t.Fatalf("submit without documents: %d %s", r.status, r.body)
	}
	if r := c.upload("/kyc/documents", "x.html", "text/html", []byte("<html>"), map[string]string{"type": "national_card"}); r.status != 422 ||
		r.code() != "unsupported_file" {
		t.Fatalf("html document: %d %s", r.status, r.body)
	}
	if r := c.upload("/kyc/documents", "c.jpg", "image/jpeg", kycJPEG, map[string]string{"type": "passport"}); r.status != 422 {
		t.Fatalf("bad type: %d %s", r.status, r.body)
	}
	card := c.must(c.upload("/kyc/documents", "card.jpg", "image/jpeg", kycJPEG, map[string]string{"type": "national_card"}), http.StatusCreated)
	if card["status"] != "pending" || card["contentType"] != "image/jpeg" || card["fileName"] != "card.jpg" {
		t.Fatalf("document = %v", card)
	}
	selfie := c.must(c.upload("/kyc/documents", "selfie.png", "image/png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
		map[string]string{"type": "selfie"}), http.StatusCreated)
	extra := c.must(c.upload("/kyc/documents", "x.pdf", "application/pdf", []byte("%PDF-1.4\n"), map[string]string{"type": "other"}), http.StatusCreated)
	docs := listOf(c.must(c.do(http.MethodGet, "/kyc/documents", nil), http.StatusOK), "items")
	if len(docs) != 3 {
		t.Fatalf("documents = %v", docs)
	}

	// Another account sees none of them and cannot touch them.
	otherDocs := other.do(http.MethodGet, "/kyc/documents", nil)
	mustContainNone(t, "other's documents", otherDocs.body, []string{card["id"].(string), selfie["id"].(string)})
	if r := other.do(http.MethodDelete, "/kyc/documents/"+card["id"].(string), nil); r.status != 404 {
		t.Fatalf("cross-account delete: %d %s", r.status, r.body)
	}
	c.must(c.do(http.MethodDelete, "/kyc/documents/"+extra["id"].(string), nil), http.StatusNoContent)

	st = c.must(c.do(http.MethodPost, "/kyc/submit", nil), http.StatusOK)
	if kycStep(st, "review", 1) != "waiting" {
		t.Fatalf("after submit = %v", st)
	}
	if r := c.do(http.MethodPost, "/kyc/submit", nil); r.status != 409 || r.code() != "kyc_in_review" {
		t.Fatalf("submit twice: %d %s", r.status, r.body)
	}
	if r := c.do(http.MethodDelete, "/kyc/documents/"+card["id"].(string), nil); r.status != 409 || r.code() != "document_locked" {
		t.Fatalf("delete in review: %d %s", r.status, r.body)
	}
	// Liveness needs level 1; a session of another account is not found.
	if r := c.do(http.MethodPost, "/kyc/liveness/sessions", nil); r.status != 409 || r.code() != "level1_required" {
		t.Fatalf("liveness at level 0: %d %s", r.status, r.body)
	}
	sess := other.must(other.do(http.MethodPost, "/kyc/liveness/sessions", nil), http.StatusCreated)
	if r := c.upload("/kyc/liveness/sessions/"+sess["id"].(string), "v.webm", "video/webm", kycWebM, nil); r.status != 404 {
		t.Fatalf("cross-account liveness: %d %s", r.status, r.body)
	}
	if r := c.do(http.MethodPost, "/kyc/commitment", nil); r.status != 409 || r.code() != "level1_required" {
		t.Fatalf("commitment at level 0: %d %s", r.status, r.body)
	}
	if r := c.do(http.MethodPost, "/kyc/company", map[string]any{"nationalId": "10100000141", "consent": true}); r.status != 409 ||
		r.code() != "not_company_account" {
		t.Fatalf("company on an individual account: %d %s", r.status, r.body)
	}
}

func TestKycCompanyAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := kycLevel1(t, env, "09121000321", "company", "0045678901")
	if r := c.do(http.MethodPost, "/kyc/company", map[string]any{"nationalId": "10100000142", "consent": true}); r.status != 422 ||
		r.code() != "invalid_company_id" {
		t.Fatalf("bad company id: %d %s", r.status, r.body)
	}
	st := c.must(c.do(http.MethodPost, "/kyc/company", map[string]any{"nationalId": "10100000141", "economicCode": "411111111111",
		"consent": true}), http.StatusAccepted)
	if kycStep(st, "company", 2) != "waiting" || st["company"].(map[string]any)["nationalId"] != "10100000141" {
		t.Fatalf("company submitted = %v", st)
	}
	kycRunChecks(t, env, c.tenantID())
	st = c.must(c.do(http.MethodGet, "/kyc", nil), http.StatusOK)
	co := st["company"].(map[string]any)
	if co["status"] != "active" || co["signatoryMatch"] != true || co["name"] == nil || co["economicCode"] != "411111111111" ||
		kycStep(st, "company", 2) != "done" || kycStep(st, "liveness", 2) != "current" {
		t.Fatalf("company verified = %v", st)
	}

	// A commitment challenge locked by wrong codes answers 429.
	ch := c.must(c.do(http.MethodPost, "/kyc/commitment", nil), http.StatusAccepted)
	code := env.outboxCode("09121000321")
	wrong := "00000"
	if code == wrong {
		wrong = "11111"
	}
	for i := 0; ; i++ {
		r := c.do(http.MethodPost, "/kyc/commitment", map[string]any{"challengeId": ch["challengeId"], "code": wrong})
		if r.status == http.StatusTooManyRequests {
			if r.code() != "too_many_attempts" || r.header.Get("Retry-After") == "" || i == 0 {
				t.Fatalf("locked challenge: %d %s %v", r.status, r.body, r.header)
			}
			break
		}
		if r.status != 401 || r.code() != "invalid_code" || i > 10 {
			t.Fatalf("wrong code %d: %d %s", i, r.status, r.body)
		}
	}
	if r := c.do(http.MethodPost, "/kyc/commitment", map[string]any{"challengeId": ch["challengeId"], "code": code}); r.status != 429 {
		t.Fatalf("right code on a locked challenge: %d %s", r.status, r.body)
	}
}

// TestKycReasonCodesMatchSpec: every kyc.Reason is a KycReasonCode of the
// portal spec.
func TestKycReasonCodesMatchSpec(t *testing.T) {
	for _, r := range kyc.AllReasons() {
		if !portalgen.KycReasonCode(r).Valid() {
			t.Errorf("reason %s is not in the portal spec", r)
		}
	}
}

// kycFollow returns the body of a GET outside /portal/v1 helpers (the fake
// gateway page) with the client's cookies, without following redirects.
func kycFollow(t *testing.T, c *portalClient, url string) (int, http.Header, string) {
	t.Helper()
	res, err := c.hc.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}
