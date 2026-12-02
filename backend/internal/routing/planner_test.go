package routing

import (
	"testing"

	"tekmapayamak/internal/providers"
)

// TestCandidateKind: capability breakers are checked with the shape each
// candidate is actually sent, the same key the submit worker trips.
func TestCandidateKind(t *testing.T) {
	tests := []struct {
		kind         providers.SubmitKind
		usesTemplate bool
		want         providers.SubmitKind
	}{
		{providers.SubmitTemplate, true, providers.SubmitTemplate},
		{providers.SubmitTemplate, false, providers.SubmitBroadcast}, // rendered OTP text
		{providers.SubmitBroadcast, false, providers.SubmitBroadcast},
		{providers.SubmitP2P, false, providers.SubmitP2P},
		{0, false, 0},
	}
	for _, tt := range tests {
		if got := candidateKind(tt.kind, tt.usesTemplate); got != tt.want {
			t.Errorf("candidateKind(%v, %v) = %v, want %v", tt.kind, tt.usesTemplate, got, tt.want)
		}
	}
}
