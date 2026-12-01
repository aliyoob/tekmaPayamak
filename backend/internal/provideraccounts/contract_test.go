package provideraccounts

import "testing"

func TestCircuitStateValid(t *testing.T) {
	tests := []struct {
		s    CircuitState
		want bool
	}{
		{CircuitClosed, true},
		{CircuitOpen, true},
		{CircuitHalfOpen, true},
		{"", false},
		{"half-open", false},
	}
	for _, tt := range tests {
		if got := tt.s.Valid(); got != tt.want {
			t.Errorf("CircuitState(%q).Valid() = %v, want %v", tt.s, got, tt.want)
		}
	}
}
