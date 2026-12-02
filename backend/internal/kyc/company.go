package kyc

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/tenant"
)

// CompanyInput is a company registration (submitKycCompany).
type CompanyInput struct {
	TenantID     string
	UserID       string
	NationalID   string // شناسه ملی, 11 digits
	EconomicCode string // optional, 12 digits
	IP           string
	UserAgent    string
}

// SubmitCompany registers the company of a company account and starts the
// legal entity check in the background. It needs the representative's
// level 1 (the signatory match uses their verified national code). The
// tenant's KYC status does not change (it stays verified); the company
// step shows the progress.
func (s *Service) SubmitCompany(ctx context.Context, in CompanyInput) (State, error) {
	now := s.now()
	nid := NormalizeDigits(in.NationalID)
	if !ValidCompanyID(nid) {
		return State{}, ErrInvalidCompanyID
	}
	econ := NormalizeDigits(in.EconomicCode)
	if econ != "" && (len(econ) != 12 || !allDigits(econ)) {
		return State{}, ErrInvalidDecision
	}
	inputHash, err := s.hash(ctx, "company", nid)
	if err != nil {
		return State{}, err
	}
	_, canCheck := s.inq.(LegalEntityInquirer)
	id := ids.NewString()
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, in.TenantID)
		if err != nil {
			return mapTenantErr(err)
		}
		if t.Type != tenant.TypeCompany {
			return ErrNotCompanyAccount
		}
		if t.KYCLevel >= 2 {
			return ErrAlreadyVerified
		}
		if t.KYCLevel < 1 || t.KYCStatus != tenant.KYCVerified {
			return ErrLevel1Required
		}
		p, err := loadProfile(ctx, tx, t.ID, true)
		if err != nil {
			return err
		}
		if !p.ReviewRequestedAt.IsZero() {
			return ErrInReview
		}
		cur, err := loadOptionalSubject(ctx, tx, p.CompanyID, true)
		if err != nil {
			return err
		}
		if cur != nil {
			switch cur.Status {
			case subjectChecking:
				return ErrInProgress
			case subjectVerified:
				return ErrAlreadyVerified
			}
		}
		var n int
		var oldest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), min(created_at) FROM kyc_subjects WHERE tenant_id = $1 AND kind = 'company' AND created_at > $2`,
			t.ID, now.Add(-24*time.Hour)).Scan(&n, &oldest); err != nil {
			return err
		}
		if n >= s.opts.AttemptsPerDay {
			retry := time.Hour
			if oldest != nil {
				retry = oldest.Add(24 * time.Hour).Sub(now)
			}
			return &LimitError{Code: CodeAttemptsExceeded, RetryAfter: retry}
		}
		consent, err := s.insertConsent(ctx, tx, t.ID, in.UserID, ConsentCompanyInquiry, CompanyConsentVersion, CompanyConsentText,
			in.IP, in.UserAgent, "", now)
		if err != nil {
			return err
		}
		status := subjectChecking
		if !canCheck {
			status = subjectPending
		}
		if cur != nil {
			if _, err := tx.Exec(ctx, `UPDATE kyc_subjects SET status = 'superseded', updated_at = $2 WHERE id = $1`, cur.ID, now); err != nil {
				return err
			}
		}
		x := subject{ID: id, TenantID: t.ID, Kind: "company", Role: "company", Status: status, InputHash: inputHash,
			CompanyNationalID: nid, EconomicCode: econ, CreatedBy: in.UserID, CreatedAt: now}
		if err := insertSubject(ctx, tx, x); err != nil {
			return err
		}
		p.CompanyID, p.Reason, p.StateChangedAt = id, "", now
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, t.ID, "kyc.company_submit", nil, map[string]any{"subjectId": id, "companyNationalId": nid,
			"consentId": consent, "consentVersion": CompanyConsentVersion, "status": status}); err != nil {
			return err
		}
		if !canCheck {
			return s.notifyEvent(ctx, tx, t.ID, notify.KindKYCPending, titlePending, bodyPending)
		}
		_, err = s.jobs.InsertTx(ctx, tx, CheckArgs{SubjectID: id}, nil)
		return err
	})
	if err != nil {
		return State{}, err
	}
	return s.State(ctx, in.TenantID)
}

// companyResult is what the legal entity check found.
type companyResult struct {
	outcome        string // outcomePass | outcomeFail | outcomeReview
	reason         Reason
	company        Company
	signatoryMatch *bool
	sigHashes      []string
}

// companyRecord is the part of Company kept (and cached): signatories only
// as keyed hashes of their national codes.
type companyRecord struct {
	NationalID         string   `json:"nationalId"`
	Name               string   `json:"name"`
	RegistrationNumber string   `json:"registrationNumber"`
	Status             string   `json:"status"`
	EconomicCode       string   `json:"economicCode"`
	Address            string   `json:"address"`
	PostalCode         string   `json:"postalCode"`
	SignatoryHashes    []string `json:"signatoryHashes"`
}

// runCompanyChecks runs the legal entity check of company subject x and
// matches the representative (the account's verified person) with its
// signatories.
func (s *Service) runCompanyChecks(ctx context.Context, x subject) (companyResult, error) {
	le, ok := s.inq.(LegalEntityInquirer)
	if !ok {
		return companyResult{outcome: outcomeReview, reason: ReasonProviderUnavailable}, nil
	}
	var rec companyRecord
	o, err := s.inquire(ctx, x.TenantID, x.ID, CheckLegalEntity, x.InputHash, &rec, func(ctx context.Context) (any, Reason, error) {
		c, err := le.Company(ctx, x.CompanyNationalID)
		if err != nil {
			return nil, "", err
		}
		r := companyRecord{NationalID: x.CompanyNationalID, Name: c.Name, RegistrationNumber: c.RegistrationNumber,
			Status: string(c.Status), EconomicCode: c.EconomicCode, Address: c.Address, PostalCode: c.PostalCode}
		for _, sg := range c.Signatories {
			code := NormalizeDigits(sg.NationalCode)
			if !ValidNationalCode(code) {
				continue
			}
			h, err := s.NationalCodeHash(ctx, code)
			if err != nil {
				return nil, "", err
			}
			r.SignatoryHashes = append(r.SignatoryHashes, h)
		}
		switch c.Status {
		case CompanyDissolved, CompanyLiquidating:
			return r, ReasonCompanyInactive, nil
		}
		return r, "", nil
	})
	if err != nil {
		return companyResult{}, err
	}
	res := companyResult{company: Company{NationalID: rec.NationalID, Name: rec.Name, RegistrationNumber: rec.RegistrationNumber,
		Status: CompanyStatus(rec.Status), EconomicCode: rec.EconomicCode, Address: rec.Address, PostalCode: rec.PostalCode},
		sigHashes: rec.SignatoryHashes}
	if o.Outcome != outcomePass {
		res.outcome, res.reason = o.Outcome, orReason(o.Reason, ReasonCompanyNotFound)
		return res, nil
	}
	if res.company.Status != CompanyActive {
		res.outcome, res.reason = outcomeReview, ReasonOther
		return res, nil
	}

	// Signatory match against the representative's verified national code.
	p, err := loadProfile(ctx, s.db, x.TenantID, false)
	if err != nil {
		return res, err
	}
	person, err := loadOptionalSubject(ctx, s.db, p.PersonID, false)
	if err != nil {
		return res, err
	}
	res.outcome = outcomePass
	if person == nil || person.Status != subjectVerified || person.NationalCodeHash == "" {
		return res, nil
	}
	if si, ok := s.inq.(SignatoryInquirer); ok {
		sec, err := s.openPerson(*person)
		if err != nil {
			return res, err
		}
		h, err := s.hash(ctx, "signatory", x.CompanyNationalID, sec.NationalCode)
		if err != nil {
			return res, err
		}
		o, err := s.inquire(ctx, x.TenantID, x.ID, CheckSignatory, h, nil, func(ctx context.Context) (any, Reason, error) {
			m, err := si.IsSignatory(ctx, x.CompanyNationalID, sec.NationalCode)
			if err == nil && !m.Matched {
				return m, ReasonNotSignatory, nil
			}
			return m, "", err
		})
		if err != nil {
			return res, err
		}
		match := o.Outcome == outcomePass
		res.signatoryMatch = &match
		return res, nil
	}
	if len(rec.SignatoryHashes) > 0 {
		match := slices.Contains(rec.SignatoryHashes, person.NationalCodeHash)
		res.signatoryMatch = &match
	}
	return res, nil
}

// finishCompany applies the result of the legal entity check: the company
// is verified (registry name, address and economic code go to the tenant
// for invoices; a non-signatory representative needs documents), rejected
// (company_not_found, company_inactive) or left for manual review.
func (s *Service) finishCompany(ctx context.Context, id string, res companyResult) error {
	now := s.now()
	return db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		x0, err := loadSubject(ctx, tx, id, false)
		if err != nil {
			return err
		}
		t, err := tenant.LockKYC(ctx, tx, x0.TenantID)
		if err != nil {
			return err
		}
		x, err := loadSubject(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if x.Status != subjectChecking {
			return nil
		}
		p, err := loadProfile(ctx, tx, t.ID, true)
		if err != nil {
			return err
		}
		c := res.company
		if c.Name != "" {
			x.CompanyName, x.RegistrationNumber, x.RegisteredAddress, x.RegisteredPostalCode = c.Name, c.RegistrationNumber, c.Address, c.PostalCode
		}
		if c.Status != "" {
			x.CompanyStatus = string(c.Status)
		}
		if x.EconomicCode == "" {
			x.EconomicCode = c.EconomicCode
		}
		x.SignatoryHashes, x.SignatoryMatch, x.Reason = res.sigHashes, res.signatoryMatch, res.reason
		var kind notify.Kind
		var title, body string
		switch res.outcome {
		case outcomePass:
			x.Status, x.VerifiedAt, x.Reason = subjectVerified, now, ""
			p.Reason = ""
			kind, title, body = notify.KindKYCPending, titleCompanyOK, bodyCompanyOK
		case outcomeReview:
			x.Status = subjectPending
			p.Reason = res.reason
			kind, title, body = notify.KindKYCPending, titlePending, bodyPending
		default:
			x.Status = subjectRejected
			p.Reason = res.reason
			kind, title, body = notify.KindKYCRejected, titleCompanyFailed, res.reason.Text()
		}
		p.StateChangedAt = now
		if err := updateSubject(ctx, tx, x, now); err != nil {
			return err
		}
		if x.Status == subjectVerified {
			if err := s.applyCompanyToTenant(ctx, tx, t.ID, x, now); err != nil {
				return err
			}
		}
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, t.ID, "kyc.company_result", nil, map[string]any{"subjectId": x.ID, "outcome": res.outcome,
			"reason": res.reason, "companyStatus": x.CompanyStatus, "signatoryMatch": x.SignatoryMatch}); err != nil {
			return err
		}
		if err := s.notifyEvent(ctx, tx, t.ID, kind, title, body); err != nil {
			return err
		}
		if x.Status == subjectVerified {
			_, err := s.maybeLevel2(ctx, tx, t.ID, now)
			return err
		}
		return nil
	})
}

// applyCompanyToTenant copies a verified company's registry data to the
// tenant (invoice buyer).
func (s *Service) applyCompanyToTenant(ctx context.Context, tx pgx.Tx, tenantID string, x subject, now time.Time) error {
	ch := tenant.KYCChange{}
	if x.CompanyName != "" {
		name := strings.TrimSpace(x.CompanyName)
		ch.LegalName = &name
	}
	if x.EconomicCode != "" {
		ch.EconomicCode = &x.EconomicCode
	}
	if x.RegisteredAddress != "" {
		ch.RegisteredAddress = &x.RegisteredAddress
	}
	if x.RegisteredPostalCode != "" {
		ch.PostalCode = &x.RegisteredPostalCode
	}
	_, _, err := tenant.ApplyKYC(ctx, tx, tenantID, ch, now)
	return err
}

// maybeLevel2 grants level 2 when the automatic path is complete: level 1,
// liveness passed, the commitment signed and, for a company account, the
// company verified with the representative as a signatory. It returns
// whether it granted.
func (s *Service) maybeLevel2(ctx context.Context, tx pgx.Tx, tenantID string, now time.Time) (bool, error) {
	t, err := tenant.LockKYC(ctx, tx, tenantID)
	if err != nil {
		return false, err
	}
	if t.KYCLevel != 1 || t.KYCStatus != tenant.KYCVerified {
		return false, nil
	}
	p, err := loadProfile(ctx, tx, tenantID, true)
	if err != nil {
		return false, err
	}
	if p.LivenessPassedAt.IsZero() || !p.commitmentSigned() {
		return false, nil
	}
	if t.Type == tenant.TypeCompany {
		c, err := loadOptionalSubject(ctx, tx, p.CompanyID, false)
		if err != nil {
			return false, err
		}
		if c == nil || c.Status != subjectVerified || c.SignatoryMatch == nil || !*c.SignatoryMatch {
			return false, nil
		}
	}
	level := 2
	before, after, err := tenant.ApplyKYC(ctx, tx, tenantID, tenant.KYCChange{Level: &level, Activate: !s.opts.NoAutoActivate}, now)
	if err != nil {
		return false, err
	}
	p.clearReview()
	p.Reason, p.StateChangedAt = "", now
	if err := saveProfile(ctx, tx, p, now); err != nil {
		return false, err
	}
	if err := record(ctx, tx, now, tenantID, "kyc.level2", map[string]any{"kycLevel": before.KYCLevel, "status": before.Status},
		map[string]any{"kycLevel": after.KYCLevel, "status": after.Status, "path": "automatic"}); err != nil {
		return false, err
	}
	return true, s.notifyEvent(ctx, tx, tenantID, notify.KindKYCVerified, titleVerified2, bodyVerified2)
}
