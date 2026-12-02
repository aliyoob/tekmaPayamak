package routing

import (
	"slices"
	"testing"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

func TestRuleMatchesAndApply(t *testing.T) {
	mci := msisdn.OperatorMCI
	r := Rule{Enabled: true, TrafficClass: ClassOTP, Operator: &mci, AccountIDs: []string{"c", "x", "a"}}
	q := Query{Class: ClassOTP, Operator: msisdn.OperatorMCI, Line: lines.Line{Number: "1"}}
	if !r.Matches(q) {
		t.Fatal("should match")
	}
	q.Operator = msisdn.OperatorIrancell
	if r.Matches(q) {
		t.Fatal("operator condition ignored")
	}
	line := []string{"a", "b", "c"}
	if got := r.Apply(line); !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Fatalf("apply = %v (rules reorder, never add)", got)
	}
	r.Exclusive = true
	if got := r.Apply(line); !slices.Equal(got, []string{"c", "a"}) {
		t.Fatalf("exclusive = %v", got)
	}
	r.Enabled = false
	if r.Matches(Query{Class: ClassOTP, Operator: msisdn.OperatorMCI}) {
		t.Fatal("disabled rule matched")
	}
}

func TestValidateRule(t *testing.T) {
	ok := Rule{Name: "r", Priority: 1, AccountIDs: []string{"01a23403-ff66-7b56-b91a-c5c84575c427"}}
	if err := validateRule(ok); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Rule{
		{Name: "", Priority: 1, AccountIDs: ok.AccountIDs},
		{Name: "r", Priority: -1, AccountIDs: ok.AccountIDs},
		{Name: "r", Priority: 1},
		{Name: "r", Priority: 1, AccountIDs: []string{"nope"}},
		{Name: "r", Priority: 1, AccountIDs: ok.AccountIDs, TrafficClass: "vip"},
	} {
		if validateRule(bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestKeyFor(t *testing.T) {
	if _, ok := KeyFor(providers.ScopeRecipient, "a", "l", "t", providers.SubmitBroadcast); ok {
		t.Fatal("recipient scope must not trip a breaker")
	}
	if k, _ := KeyFor(providers.ScopeSenderLine, "a", "l", "t", providers.SubmitBroadcast); k.Subject != "l" {
		t.Fatalf("sender line key = %+v", k)
	}
	if k, _ := KeyFor(providers.ScopeCapability, "a", "l", "t", providers.SubmitP2P); k.Subject != "p2p" {
		t.Fatalf("capability key = %+v", k)
	}
	if k, _ := KeyFor(providers.ScopeAccount, "a", "l", "t", providers.SubmitP2P); k != AccountKey("a") {
		t.Fatalf("account key = %+v", k)
	}
}
