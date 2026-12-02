package messaging

import (
	"testing"
)

func TestNormalizeRecipients(t *testing.T) {
	got, rejs := normalizeRecipients([]string{"09121234567", "۰۹۱۲۱۲۳۴۵۶۷", "021-1234-5678", "+989351234567", "x"}, nil, true)
	if len(got) != 2 || got[0].msisdn != "989121234567" || got[1].msisdn != "989351234567" || got[1].index != 3 {
		t.Fatalf("accepted = %+v", got)
	}
	if len(rejs) != 3 || rejs[0].Reason != ReasonDuplicate || rejs[1].Reason != ReasonInvalidNumber || rejs[2].Index != 4 {
		t.Fatalf("rejected = %+v", rejs)
	}
	p2p, _ := normalizeRecipients([]string{"09121234567", "09121234567"}, []string{"a", "b"}, false)
	if len(p2p) != 2 || p2p[1].body != "b" {
		t.Fatalf("p2p keeps repeats: %+v", p2p)
	}
}

func TestRenderTemplate(t *testing.T) {
	if got := renderTemplate("کد {0} برای {1}، {0}", []string{"123", "ورود"}); got != "کد 123 برای ورود، 123" {
		t.Fatalf("render = %q", got)
	}
	if got := renderTemplate("{0} {5}", []string{"a"}); got != "a {5}" {
		t.Fatalf("missing param = %q", got)
	}
}

func TestContainsLink(t *testing.T) {
	for _, s := range []string{"see https://x.co/a", "www.shop.com", "تخفیف در digikala.com", "EXAMPLE.IR"} {
		if !containsLink(s) {
			t.Errorf("%q: link not found", s)
		}
	}
	for _, s := range []string{"سلام دنیا", "price 12.50 toman", "ساعت ۱۰.۳۰"} {
		if containsLink(s) {
			t.Errorf("%q: false link", s)
		}
	}
}

func TestIsOptOutKeyword(t *testing.T) {
	for _, s := range []string{"لغو11", "لغو ۱۱", " لغو١١ ", "STOP", "لغو 11."} {
		if !IsOptOutKeyword(s) {
			t.Errorf("%q: not recognized", s)
		}
	}
	for _, s := range []string{"لغو", "11", "لغو سفارش 11", "stopped"} {
		if IsOptOutKeyword(s) {
			t.Errorf("%q: false opt-out", s)
		}
	}
}

func TestContentVerdict(t *testing.T) {
	rules := []ContentRule{
		{Name: "b", Pattern: "قمار", Match: MatchKeyword, Action: ActionBlock, Scope: ScopeAll, Enabled: true},
		{Name: "ad", Pattern: "حراج", Match: MatchKeyword, Action: ActionBlock, Scope: ScopeAdvert, Enabled: true},
		{Name: "r", Pattern: `وام\s+فوری`, Match: MatchRegex, Action: ActionReview, Scope: ScopeAll, Enabled: true},
		{Name: "off", Pattern: "سلام", Match: MatchKeyword, Action: ActionBlock, Scope: ScopeAll, Enabled: false},
	}
	if b, _ := contentVerdict(rules, []string{"سایت قمار"}, false); b != "b" {
		t.Fatalf("block = %q", b)
	}
	if b, _ := contentVerdict(rules, []string{"حراج"}, false); b != "" {
		t.Fatal("advertising-only rule applied to a service line")
	}
	if b, _ := contentVerdict(rules, []string{"حراج"}, true); b != "ad" {
		t.Fatal("advertising rule not applied")
	}
	if b, f := contentVerdict(rules, []string{"وام   فوری", "سلام"}, false); b != "" || !f {
		t.Fatalf("review = %q %v", b, f)
	}
	if err := validateContentRule(ContentRule{Name: "x", Pattern: "(", Match: MatchRegex, Action: ActionBlock, Scope: ScopeAll}); err == nil {
		t.Fatal("bad regex accepted")
	}
}

func TestPrepare(t *testing.T) {
	_, err := prepare(SendInput{Kind: KindOTP, Recipients: []string{"09121111111", "09122222222"}})
	if err == nil {
		t.Fatal("otp with two recipients accepted")
	}
	p, err := prepare(SendInput{Kind: KindP2P, P2P: []P2PItem{{Recipient: "09121111111", Body: "x"}, {Recipient: "bad", Body: "y"}}})
	if err != nil || len(p.recipients) != 1 || len(p.rejected) != 1 || p.total != 2 {
		t.Fatalf("p2p prepare = %+v, %v", p, err)
	}
	if _, err := prepare(SendInput{Kind: KindP2P, P2P: []P2PItem{{Recipient: "09121111111", Body: ""}}}); err == nil {
		t.Fatal("empty p2p body accepted")
	}
}

func TestCanonicalPrefix(t *testing.T) {
	for in, want := range map[string]string{"0912": "98912", "+98912": "98912", "۰۹۱۲": "98912", "912": "98912",
		"00989": "989", "09121234567": "989121234567", "": ""} {
		if got := canonicalPrefix(in); got != want {
			t.Errorf("canonicalPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}
