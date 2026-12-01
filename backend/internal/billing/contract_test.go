package billing

import (
	"errors"
	"testing"

	"tekmapayamak/internal/platform/money"
)

func TestChargeGross(t *testing.T) {
	tests := []struct {
		name string
		c    Charge
		want money.Rial
	}{
		{"zero", Charge{}, 0},
		{"net only", Charge{Net: 1000}, 1000},
		{"all parts", Charge{Net: 1000, VAT: 100, Levy: 40}, 1140},
	}
	for _, tt := range tests {
		if got := tt.c.Gross(); got != tt.want {
			t.Errorf("%s: Gross() = %d, want %d", tt.name, got, tt.want)
		}
	}
}

// Consumers branch on these with errors.Is, so they must stay distinct.
func TestErrorsDistinct(t *testing.T) {
	all := []error{
		ErrInsufficientFunds, ErrHoldNotFound, ErrHoldExceeded, ErrHoldClosed,
		ErrRefConflict, ErrInvalidRequest, ErrNoPrice,
	}
	for i, a := range all {
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("errors.Is(%v, %v) = true", a, b)
			}
		}
	}
}
