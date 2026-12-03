package messaging

import (
	"fmt"
	"testing"
)

func TestSplitPanel(t *testing.T) {
	nums := func(start, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("0912%07d", start+i)
		}
		return out
	}
	tests := []struct {
		name       string
		recipients []string
		wantParts  []int
	}{
		{"one part", nums(0, 3), []int{3}},
		{"exactly one request", nums(0, MaxRecipients), []int{MaxRecipients}},
		{"two parts", nums(0, MaxRecipients+1), []int{MaxRecipients, 1}},
		// A number of part 1 repeated after it is dropped; a repeat within
		// a part stays for intake to reject as a duplicate.
		{"cross-part duplicate dropped", append(nums(0, MaxRecipients), "+98 912 000 0005", "09120000005"), []int{MaxRecipients}},
		{"in-part duplicate kept", []string{"09121111111", "989121111111", "abc"}, []int{3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ins := splitPanel(PanelSend{TenantID: "t", UserID: "u", Kind: KindSMS, Recipients: tt.recipients, Body: "b",
				IdempotencyKey: "k", RequestHash: "h"})
			if len(ins) != len(tt.wantParts) {
				t.Fatalf("parts = %d, want %d", len(ins), len(tt.wantParts))
			}
			for i, in := range ins {
				if len(in.Recipients) != tt.wantParts[i] {
					t.Errorf("part %d: %d recipients, want %d", i, len(in.Recipients), tt.wantParts[i])
				}
				if want := fmt.Sprintf("u:u:k#%d", i); in.IdempotencyKey != want || in.RequestHash != "h" {
					t.Errorf("part %d: key %q hash %q", i, in.IdempotencyKey, in.RequestHash)
				}
				if in.Source != SourcePanel || in.APIKeyID != "" {
					t.Errorf("part %d: source %q api key %q", i, in.Source, in.APIKeyID)
				}
			}
		})
	}
	p2p := make([]P2PItem, 2*MaxP2PMessages+1)
	ins := splitPanel(PanelSend{Kind: KindP2P, P2P: p2p})
	if len(ins) != 3 || len(ins[2].P2P) != 1 || ins[0].IdempotencyKey != "" {
		t.Fatalf("p2p parts = %d", len(ins))
	}
}

func TestAggregatePanel(t *testing.T) {
	res := aggregatePanel([]SendResult{
		{RequestID: "a", Status: "deferred", Accepted: 2, TotalParts: 4, TotalPrice: 100},
		{RequestID: "b", Status: "deferred", Accepted: 1, TotalParts: 2, TotalPrice: 50},
	}, 5)
	if len(res.RequestIDs) != 2 || res.Accepted != 3 || res.Rejected != 2 || res.TotalParts != 6 || res.TotalPrice != 150 ||
		res.Status != "deferred" {
		t.Fatalf("aggregate = %+v", res)
	}
}

func TestQuoteHelpers(t *testing.T) {
	for _, tt := range []struct {
		body string
		want bool
	}{
		{"تخفیف\nلغو۱۱", true},
		{"لغو 11", true},
		{"لغو‌۱۱", true}, // ZWNJ
		{"لغو١١", true},  // Arabic-Indic digits
		{"تخفیف", false},
		{"لغو 12", false},
	} {
		if got := HasOptOutHint(tt.body); got != tt.want {
			t.Errorf("HasOptOutHint(%q) = %v", tt.body, got)
		}
	}
	for _, tt := range []struct {
		r    Rejection
		want string
	}{
		{Rejection{Recipient: "02112345678", Reason: ReasonInvalidNumber}, IssueLandline},
		{Rejection{Recipient: "+14155550100", Reason: ReasonInvalidNumber}, IssueForeign},
		{Rejection{Recipient: "abc", Reason: ReasonInvalidNumber}, IssueInvalid},
		{Rejection{Recipient: "989121111111", Reason: ReasonDuplicate}, IssueDuplicate},
		{Rejection{Recipient: "989121111111", Reason: ReasonBlacklisted}, IssueBlacklisted},
	} {
		if got := issueReason(tt.r); got != tt.want {
			t.Errorf("issueReason(%+v) = %q, want %q", tt.r, got, tt.want)
		}
	}
	issues := quoteIssues(SendInput{Kind: KindSMS, Recipients: []string{"a", "b", " 0212 "}},
		[]Rejection{{Index: 2, Recipient: "x", Reason: ReasonOptedOut}, {Index: 0, Recipient: "a", Reason: ReasonInvalidNumber}})
	if len(issues) != 2 || issues[0].Index != 0 || issues[0].Reason != IssueInvalid || issues[1].Reason != IssueOptedOut {
		t.Fatalf("issues = %+v", issues)
	}
}
