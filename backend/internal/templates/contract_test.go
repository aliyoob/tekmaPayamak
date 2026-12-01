package templates

import (
	"errors"
	"testing"
)

func TestCheckParams(t *testing.T) {
	approved := Template{Status: StatusApproved, ParamCount: 2}
	tests := []struct {
		name    string
		tpl     Template
		params  []string
		wantErr error
	}{
		{"ok", approved, []string{"1234", "5"}, nil},
		{"too few", approved, []string{"1234"}, ErrParamCount},
		{"too many", approved, []string{"1", "2", "3"}, ErrParamCount},
		{"no params expected", Template{Status: StatusApproved}, nil, nil},
		{"pending", Template{Status: StatusPending, ParamCount: 1}, []string{"x"}, ErrNotApproved},
		{"rejected", Template{Status: StatusRejected}, nil, ErrNotApproved},
		{"zero value", Template{}, nil, ErrNotApproved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.tpl.CheckParams(tt.params); !errors.Is(err, tt.wantErr) {
				t.Errorf("CheckParams(%v) = %v, want %v", tt.params, err, tt.wantErr)
			}
		})
	}
}
