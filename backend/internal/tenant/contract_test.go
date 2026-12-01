package tenant

import (
	"context"
	"errors"
	"testing"
)

func TestAPIKeyContext(t *testing.T) {
	if _, ok := APIKeyFrom(context.Background()); ok {
		t.Fatal("APIKeyFrom(empty ctx) ok = true")
	}
	scopes := []Scope{ScopeSMSSend}
	in := APIKeyPrincipal{TenantID: "t1", KeyID: "k1", Scopes: scopes, Live: true}
	ctx := WithAPIKey(context.Background(), in)
	scopes[0] = ScopeAccount // must not leak into the stored principal

	got, ok := APIKeyFrom(ctx)
	if !ok {
		t.Fatal("APIKeyFrom ok = false")
	}
	if got.TenantID != "t1" || got.KeyID != "k1" || !got.Live {
		t.Errorf("APIKeyFrom = %+v", got)
	}
	if !got.Has(ScopeSMSSend) || got.Has(ScopeAccount) {
		t.Errorf("stored scopes = %v, want [%s]", got.Scopes, ScopeSMSSend)
	}
}

func TestAPIKeyPrincipalHas(t *testing.T) {
	p := APIKeyPrincipal{Scopes: []Scope{ScopeSMSSend, ScopeRead}}
	tests := []struct {
		scope Scope
		want  bool
	}{
		{ScopeSMSSend, true},
		{ScopeRead, true},
		{ScopeOTPSend, false},
		{"", false},
	}
	for _, tt := range tests {
		if got := p.Has(tt.scope); got != tt.want {
			t.Errorf("Has(%q) = %v, want %v", tt.scope, got, tt.want)
		}
	}
}

func TestTenantCanSend(t *testing.T) {
	tests := []struct {
		name   string
		status Status
		kyc    KYCStatus
		want   bool
	}{
		{"active verified", StatusActive, KYCVerified, true},
		{"active without kyc (fake)", StatusActive, "", false},
		{"active pending kyc", StatusActive, KYCPending, false},
		{"pending_kyc", StatusPendingKYC, KYCPending, false},
		{"suspended verified", StatusSuspended, KYCVerified, false},
		{"closed verified", StatusClosed, KYCVerified, false},
		{"zero value", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (Tenant{Status: tt.status, KYCStatus: tt.kyc}).CanSend(); got != tt.want {
				t.Errorf("CanSend() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckStatusChange(t *testing.T) {
	tests := []struct {
		to      Status
		kyc     KYCStatus
		wantErr error
	}{
		{StatusActive, KYCVerified, nil},
		{StatusActive, KYCPending, ErrKYCRequired},
		{StatusActive, KYCRejected, ErrKYCRequired},
		{StatusActive, KYCNotSubmitted, ErrKYCRequired},
		{StatusActive, "", ErrKYCRequired},
		{StatusPendingKYC, KYCRejected, nil},
		{StatusSuspended, KYCNotSubmitted, nil},
		{StatusClosed, KYCPending, nil},
		{"deleted", KYCVerified, ErrInvalidStatus},
		{"", KYCVerified, ErrInvalidStatus},
	}
	for _, tt := range tests {
		t.Run(string(tt.to)+"/"+string(tt.kyc), func(t *testing.T) {
			if err := CheckStatusChange(tt.to, tt.kyc); !errors.Is(err, tt.wantErr) {
				t.Errorf("CheckStatusChange(%q, %q) = %v, want %v", tt.to, tt.kyc, err, tt.wantErr)
			}
		})
	}
}

func TestValid(t *testing.T) {
	for _, s := range []Status{StatusPendingKYC, StatusActive, StatusSuspended, StatusClosed} {
		if !s.Valid() {
			t.Errorf("Status %q invalid", s)
		}
	}
	for _, k := range []KYCStatus{KYCNotSubmitted, KYCPending, KYCVerified, KYCRejected} {
		if !k.Valid() {
			t.Errorf("KYCStatus %q invalid", k)
		}
	}
	if Status("ACTIVE").Valid() || KYCStatus("approved").Valid() {
		t.Error("unexpected Valid() = true")
	}
}
