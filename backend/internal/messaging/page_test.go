package messaging

import (
	"errors"
	"net/http"
	"testing"

	"tekmapayamak/internal/platform/httpx"
)

func TestPageOf(t *testing.T) {
	cur := "abc"
	n := func(v int) *int { return &v }
	for _, tc := range []struct {
		name   string
		limit  *int
		want   Page
		reject bool
	}{
		{"absent", nil, Page{Cursor: cur}, false},
		{"min", n(1), Page{Cursor: cur, Limit: 1}, false},
		{"max", n(MaxPageLimit), Page{Cursor: cur, Limit: MaxPageLimit}, false},
		{"zero", n(0), Page{}, true},
		{"negative", n(-5), Page{}, true},
		{"over", n(MaxPageLimit + 1), Page{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := PageOf(&cur, tc.limit)
			if tc.reject {
				var he *httpx.Error
				if !errors.As(err, &he) || he.Status != http.StatusBadRequest || he.Code != httpx.CodeInvalidRequest ||
					len(he.Fields) != 1 || he.Fields[0].Field != "limit" {
					t.Fatalf("err = %#v, want 400 invalid_request on limit", err)
				}
				return
			}
			if err != nil || p != tc.want {
				t.Fatalf("PageOf = %+v, %v; want %+v", p, err, tc.want)
			}
		})
	}
	if p, err := PageOf(nil, nil); err != nil || p != (Page{}) {
		t.Fatalf("PageOf(nil, nil) = %+v, %v", p, err)
	}
}

func TestContentRuleErrorNamesField(t *testing.T) {
	err := validateContentRule(ContentRule{Name: "x", Pattern: "(", Match: MatchRegex, Action: ActionBlock, Scope: ScopeAll})
	var ce *ContentRuleError
	if !errors.Is(err, ErrInvalidContentRule) || !errors.As(err, &ce) || ce.Field != "pattern" || ce.Code != "invalid_regex" {
		t.Fatalf("err = %v", err)
	}
	if err := validateContentRule(ContentRule{Name: "x", Pattern: "y", Match: MatchKeyword, Action: "nope", Scope: ScopeAll}); !errors.As(err, &ce) || ce.Field != "action" {
		t.Fatalf("err = %v", err)
	}
}
