package lines

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
)

func TestInitialChecklist(t *testing.T) {
	keys := func(items []ChecklistItem) (out []string) {
		for _, it := range items {
			k := it.Key
			if it.Done {
				k += "✓"
			}
			out = append(out, k)
		}
		return out
	}
	tests := []struct {
		in   RequestInput
		f    TenantFacts
		want []string
	}{
		{RequestInput{Kind: RequestDedicated, Prefix: "2000"}, TenantFacts{KYCLevel: 2},
			[]string{"kyc_level2✓", "commitment_letter", "operator_approval"}},
		{RequestInput{Kind: RequestDedicated, Prefix: "1000"}, TenantFacts{KYCLevel: 2, Company: true},
			[]string{"kyc_level2✓", "company✓", "commitment_letter", "operator_approval"}},
		{RequestInput{Kind: RequestServiceConversion, Prefix: "9000"}, TenantFacts{KYCLevel: 2},
			[]string{"kyc_level2✓", "commitment_letter", "consent_list", "promissory_note", "enamad", "operator_approval"}},
		{RequestInput{Kind: RequestServiceConversion, Prefix: "3000"}, TenantFacts{KYCLevel: 2, Company: true},
			[]string{"kyc_level2✓", "company✓", "commitment_letter", "consent_list", "promissory_note", "operator_approval"}},
	}
	for _, tt := range tests {
		if got := keys(initialChecklist(tt.in, tt.f)); !slices.Equal(got, tt.want) {
			t.Errorf("checklist(%+v, %+v) = %v, want %v", tt.in, tt.f, got, tt.want)
		}
	}
}

func TestLineRequests(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	tn, other := newTenant(t, pool, clk.Now()), newTenant(t, pool, clk.Now())
	lines := NewService(pool, clk)
	var notified []RequestStatus
	s := &RequestService{DB: pool, Clock: clk, OnUpdated: func(_ context.Context, _ pgx.Tx, before, after Request) error {
		if before.Status != after.Status {
			notified = append(notified, after.Status)
		}
		return nil
	}}
	full := TenantFacts{KYCLevel: 2}
	inputErr := func(err error, code string) bool {
		var ie *RequestInputError
		return errors.As(err, &ie) && ie.Code == code
	}

	if _, err := s.Create(ctx, tn, TenantFacts{KYCLevel: 1}, RequestInput{Kind: RequestDedicated, Prefix: "2000"}); !errors.Is(err, ErrKYCLevelRequired) {
		t.Fatalf("level 1 = %v", err)
	}
	if _, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated, Prefix: "3000"}); !errors.Is(err, ErrCompanyRequired) {
		t.Fatalf("3000 for an individual = %v", err)
	}
	if _, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated}); !inputErr(err, "required") {
		t.Fatalf("no prefix = %v", err)
	}
	if _, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated, Prefix: "2000", PreferredNumber: "3000123"}); !inputErr(err, "prefix_mismatch") {
		t.Fatalf("prefix mismatch = %v", err)
	}
	ded, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated, Prefix: "2000", PreferredNumber: "20001234", Note: " سلام ",
		CreatedBy: "01a23808-62ee-714f-86a8-bf57a36bbc7c"})
	if err != nil {
		t.Fatal(err)
	}
	if ded.Status != RequestSubmitted || ded.Note != "سلام" || len(ded.Checklist) != 3 || ded.TenantID != tn {
		t.Fatalf("created = %+v", ded)
	}
	if _, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated, Prefix: "5000"}); !errors.Is(err, ErrRequestOpen) {
		t.Fatalf("second open request = %v", err)
	}

	// Service conversion of an own advertising line; not of another
	// tenant's line or of a service line.
	adv, err := lines.Create(ctx, CreateInput{Number: "90001234", Type: TypeSMS, Class: ClassAdvertising})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lines.Assign(ctx, adv.ID, tn, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, other, full, RequestInput{Kind: RequestServiceConversion, LineID: adv.ID}); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("another tenant's line = %v", err)
	}
	conv, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestServiceConversion, LineID: adv.ID})
	if err != nil || conv.Prefix != "9000" || conv.LineID != adv.ID {
		t.Fatalf("conversion = %+v, %v", conv, err)
	}

	// Scoping.
	if _, err := s.Get(ctx, other, ded.ID); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("Get from another tenant = %v", err)
	}
	if _, err := s.Cancel(ctx, other, ded.ID); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("Cancel from another tenant = %v", err)
	}
	if ls, err := s.List(ctx, tn); err != nil || len(ls) != 2 || ls[0].ID != conv.ID {
		t.Fatalf("list = %+v, %v", ls, err)
	}

	// Staff follow-up.
	st := RequestInReview
	cl := []ChecklistItem{{Key: CheckKYCLevel2, Done: true}, {Key: CheckCommitmentLetter, Done: true}}
	upd, err := s.AdminUpdate(ctx, ded.ID, RequestPatch{Status: &st, Checklist: &cl})
	if err != nil || upd.Status != RequestInReview || len(upd.Checklist) != 2 || !upd.Checklist[1].Done {
		t.Fatalf("update = %+v, %v", upd, err)
	}
	bad := []ChecklistItem{{Key: "nope"}}
	if _, err := s.AdminUpdate(ctx, ded.ID, RequestPatch{Checklist: &bad}); !inputErr(err, "invalid_value") {
		t.Fatalf("bad checklist = %v", err)
	}
	rej := RequestRejected
	if _, err := s.AdminUpdate(ctx, ded.ID, RequestPatch{Status: &rej}); !inputErr(err, "note_required") {
		t.Fatalf("reject without note = %v", err)
	}
	note := "مدارک ناقص است"
	if upd, err = s.AdminUpdate(ctx, ded.ID, RequestPatch{Status: &rej, AdminNote: &note}); err != nil || upd.Status != RequestRejected {
		t.Fatalf("reject = %+v, %v", upd, err)
	}
	if _, err := s.AdminUpdate(ctx, ded.ID, RequestPatch{Status: &st}); !errors.Is(err, ErrRequestClosed) {
		t.Fatalf("update closed = %v", err)
	}
	if _, err := s.Cancel(ctx, tn, ded.ID); !errors.Is(err, ErrRequestClosed) {
		t.Fatalf("cancel closed = %v", err)
	}
	if c, err := s.Cancel(ctx, tn, conv.ID); err != nil || c.Status != RequestCanceled {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	if len(notified) != 2 || notified[0] != RequestInReview || notified[1] != RequestRejected {
		t.Fatalf("notified = %v", notified)
	}
	// Once closed, a new request of the kind may be made.
	if _, err := s.Create(ctx, tn, full, RequestInput{Kind: RequestDedicated, Prefix: "5000"}); err != nil {
		t.Fatalf("after close: %v", err)
	}
	all, _, err := s.AdminList(ctx, RequestFilter{Open: true}, 10, "")
	if err != nil || len(all) != 1 {
		t.Fatalf("open requests = %+v, %v", all, err)
	}
}
