package fake

import (
	"context"
	"errors"
	"testing"

	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/platform/jalali"
)

const code = "0012345679"

func reasonOf(err error) (kyc.ErrorClass, kyc.Reason) {
	var e *kyc.Error
	if !errors.As(err, &e) {
		return "", ""
	}
	return e.Class, e.Reason
}

func TestDevRulesCivilRegistry(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		day    int
		class  kyc.ErrorClass
		reason kyc.Reason
		alive  bool
	}{
		{1, "", "", true},
		{13, "", "", true}, // registry fine; Shahkar fails
		{14, "", "", false},
		{15, kyc.ClassTemporary, kyc.ReasonProviderUnavailable, false},
		{17, kyc.ClassPermanent, kyc.ReasonIdentityMismatch, false},
		{18, kyc.ClassPermanent, kyc.ReasonInvalidNationalCode, false},
	}
	for _, tc := range tests {
		p := New(nil)
		person, err := p.PersonIdentity(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: tc.day})
		class, reason := reasonOf(err)
		if class != tc.class || reason != tc.reason {
			t.Errorf("day %d: error %v", tc.day, err)
		}
		if err == nil && person.Alive != tc.alive {
			t.Errorf("day %d: alive = %v", tc.day, person.Alive)
		}
		if err == nil && (person.FirstName == "" || person.LastName == "") {
			t.Errorf("day %d: no name: %+v", tc.day, person)
		}
	}
	// Day 16: only the first call fails.
	p := New(nil)
	b := jalali.Date{Year: 1370, Month: 5, Day: 16}
	if _, err := p.PersonIdentity(ctx, code, b); err == nil {
		t.Fatal("day 16 first call succeeded")
	}
	if _, err := p.PersonIdentity(ctx, code, b); err != nil {
		t.Fatalf("day 16 second call: %v", err)
	}
	// Deterministic names.
	a, _ := New(nil).PersonIdentity(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 1})
	c, _ := New(nil).PersonIdentity(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 2})
	if a.FullName() != c.FullName() {
		t.Errorf("names differ: %q %q", a.FullName(), c.FullName())
	}
}

func TestDevRulesShahkarPostalCompany(t *testing.T) {
	ctx := context.Background()
	p := New(nil)
	if m, _ := p.MobileOwnership(ctx, code, "989121234567"); !m.Matched {
		t.Error("default Shahkar mismatch")
	}
	if m, _ := p.MobileOwnership(ctx, code, "989121239999"); m.Matched {
		t.Error("mobile ending 9999 matched")
	}
	_, _ = p.PersonIdentity(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 13})
	if m, _ := p.MobileOwnership(ctx, code, "989121234567"); m.Matched {
		t.Error("birth day 13 matched")
	}

	if a, err := p.PostalAddress(ctx, "1234567890"); err != nil || a.Province == "" || a.Line == "" || a.PostalCode != "1234567890" {
		t.Errorf("postal = %+v, %v", a, err)
	}
	if _, err := p.PostalAddress(ctx, "0123456789"); err == nil {
		t.Error("postal starting with 0 accepted")
	} else if _, r := reasonOf(err); r != kyc.ReasonPostalInvalid {
		t.Errorf("postal reason %s", r)
	}

	tests := []struct {
		id     string
		status kyc.CompanyStatus
		reason kyc.Reason
		sig    bool
	}{
		{"10100000141", kyc.CompanyActive, "", true},
		{"10100000160", kyc.CompanyDissolved, "", true},
		{"10100000249", kyc.CompanyLiquidating, "", true},
		{"10100000118", "", kyc.ReasonCompanyNotFound, true},
		{"10100000137", kyc.CompanyActive, "", false},
	}
	for _, tc := range tests {
		c, err := p.Company(ctx, tc.id)
		if _, r := reasonOf(err); r != tc.reason {
			t.Errorf("%s: reason %s", tc.id, r)
		}
		if err == nil && (c.Status != tc.status || c.Name == "" || len(c.EconomicCode) != 12) {
			t.Errorf("%s: company %+v", tc.id, c)
		}
		if m, _ := p.IsSignatory(ctx, tc.id, code); m.Matched != tc.sig {
			t.Errorf("%s: signatory = %v", tc.id, m.Matched)
		}
	}
}

func TestLivenessAndScripting(t *testing.T) {
	ctx := context.Background()
	p := New(nil)
	s, err := p.StartSession(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 1})
	if err != nil || s.Phrase == "" || s.ID == "" || s.ExpiresAt.IsZero() {
		t.Fatalf("session = %+v, %v", s, err)
	}
	if r, _ := p.Result(ctx, s.ID); r.Status != kyc.LivenessFailed {
		t.Errorf("result without media = %s", r.Status)
	}
	if err := p.SubmitMedia(ctx, s.ID, "video/webm", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if r, _ := p.Result(ctx, s.ID); r.Status != kyc.LivenessPassed {
		t.Errorf("result = %s", r.Status)
	}
	s19, _ := p.StartSession(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 19})
	_ = p.SubmitMedia(ctx, s19.ID, "video/webm", []byte("x"))
	if r, _ := p.Result(ctx, s19.ID); r.Status != kyc.LivenessFailed {
		t.Errorf("day 19 result = %s", r.Status)
	}

	p.SetPersonError(code, Permanent(kyc.ReasonDeceased))
	if _, err := p.PersonIdentity(ctx, code, jalali.Date{Year: 1370, Month: 5, Day: 1}); err == nil {
		t.Error("scripted error ignored")
	}
	p.SetShahkar(code, false)
	if m, _ := p.MobileOwnership(ctx, code, "989121234567"); m.Matched {
		t.Error("scripted Shahkar ignored")
	}
	p.FailNext(kyc.CheckPostal, Timeout(), 2)
	for i := range 2 {
		if _, err := p.PostalAddress(ctx, "1234567890"); err == nil {
			t.Errorf("FailNext call %d succeeded", i)
		}
	}
	if _, err := p.PostalAddress(ctx, "1234567890"); err != nil {
		t.Errorf("after FailNext: %v", err)
	}
	if n := p.Calls(kyc.CheckPostal); n != 3 {
		t.Errorf("postal calls = %d", n)
	}
	if p.Cost(kyc.CheckCivilRegistry) != 45_000 || p.Cost(kyc.CheckShahkar) != 12_000 {
		t.Error("simulated prices")
	}
	p.Reset()
	if p.Calls(kyc.CheckPostal) != 0 {
		t.Error("Reset kept calls")
	}
}
