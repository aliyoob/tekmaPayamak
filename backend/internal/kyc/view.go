package kyc

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/tenant"
)

// caseData is everything the state of one account depends on.
type caseData struct {
	t        tenant.Record
	p        profile
	person   *subject
	company  *subject
	docs     []Document
	livFail  bool
	attempts int
}

func (s *Service) loadCase(ctx context.Context, q db.Querier, tenantID string) (caseData, error) {
	var c caseData
	var err error
	if c.t, err = tenant.ReadRecord(ctx, q, tenantID); err != nil {
		return c, mapTenantErr(err)
	}
	if c.p, err = loadProfile(ctx, q, c.t.ID, false); err != nil {
		return c, err
	}
	if c.person, err = loadOptionalSubject(ctx, q, c.p.PersonID, false); err != nil {
		return c, err
	}
	if c.company, err = loadOptionalSubject(ctx, q, c.p.CompanyID, false); err != nil {
		return c, err
	}
	docs, err := tenant.ListKYCDocuments(ctx, q, c.t.ID, s.opts.MaxDocuments*2)
	if err != nil {
		return c, err
	}
	for _, d := range docs {
		c.docs = append(c.docs, toDocument(d))
	}
	if c.livFail, err = lastLivenessFailed(ctx, q, c.t.ID); err != nil {
		return c, err
	}
	if c.attempts, err = s.attemptsLeft(ctx, q, c.t.ID, s.now()); err != nil {
		return c, err
	}
	return c, nil
}

func (s *Service) stepInputOf(c caseData) stepInput {
	_, liveness := s.inq.(LivenessVerifier)
	in := stepInput{accountType: c.t.Type, kycStatus: c.t.KYCStatus, level: c.t.KYCLevel,
		livenessPassed: !c.p.LivenessPassedAt.IsZero(), livenessFailed: c.livFail,
		livenessAvailable: liveness,
		commitmentSigned:  c.p.commitmentSigned(), reviewRequested: !c.p.ReviewRequestedAt.IsZero(), reviewLevel: c.p.ReviewLevel,
		docs: c.docs}
	if c.person != nil {
		in.person, in.personReason = c.person.Status, c.person.Reason
	}
	if c.company != nil {
		in.company, in.companyReason, in.signatoryMatch = c.company.Status, c.company.Reason, c.company.SignatoryMatch
	}
	return in
}

// State returns the account's KYC state (getKyc).
func (s *Service) State(ctx context.Context, tenantID string) (State, error) {
	c, err := s.loadCase(ctx, s.db, tenantID)
	if err != nil {
		return State{}, err
	}
	return s.stateOf(c)
}

func (s *Service) stateOf(c caseData) (State, error) {
	in := s.stepInputOf(c)
	st := State{Level: c.t.KYCLevel, Status: c.t.KYCStatus, AccountType: c.t.Type, Steps: computeSteps(in),
		Rejection: c.p.Reason, AttemptsLeft: c.attempts, CommitmentSigned: in.commitmentSigned,
		LivenessPassed: in.livenessPassed, Documents: c.docs}
	if st.Documents == nil {
		st.Documents = []Document{}
	}
	if c.person != nil {
		sec, err := s.openPerson(*c.person)
		if err != nil {
			return State{}, err
		}
		st.Person = &PersonView{FullName: c.person.FullName, NationalCodeMasked: c.person.NationalCodeMasked, BirthDate: sec.BirthDate}
		if sec.Address != nil {
			st.Address = sec.Address
		}
	}
	if st.Address == nil && c.t.PostalCode != "" && c.t.Type == tenant.TypeIndividual {
		st.Address = &Address{PostalCode: c.t.PostalCode, Line: c.t.RegisteredAddress}
	}
	if c.company != nil {
		st.Company = &CompanyView{NationalID: c.company.CompanyNationalID, Name: c.company.CompanyName,
			RegistrationNumber: c.company.RegistrationNumber, Status: CompanyStatus(c.company.CompanyStatus),
			EconomicCode: c.company.EconomicCode, SignatoryMatch: c.company.SignatoryMatch}
	}
	return st, nil
}

// SubmitReview sends the case to the admin queue: at level 0 for a manual
// level 1 (after a Shahkar mismatch, a provider outage or without an
// inquiry adapter: identity documents needed), at level 1 for a manual
// level 2 (documents instead of liveness, company documents, the
// commitment signed). *IncompleteError lists what is missing.
func (s *Service) SubmitReview(ctx context.Context, tenantID, userID string) (State, error) {
	now := s.now()
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, tenantID); err != nil {
			return mapTenantErr(err)
		}
		c, err := s.loadCase(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if c.p, err = loadProfile(ctx, tx, tenantID, true); err != nil {
			return err
		}
		switch {
		case c.t.KYCLevel >= 2:
			return ErrAlreadyVerified
		case c.t.KYCStatus == tenant.KYCChecking || (c.company != nil && c.company.Status == subjectChecking):
			return ErrInProgress
		case !c.p.ReviewRequestedAt.IsZero():
			return ErrInReview
		}
		in := s.stepInputOf(c)
		level := 2
		if c.t.KYCLevel < 1 || c.t.KYCStatus != tenant.KYCVerified {
			level = 1
		}
		if missing := stepsMissing(in, level); len(missing) > 0 {
			return &IncompleteError{Missing: missing}
		}
		before := c.t.KYCStatus
		if level == 1 && c.t.KYCStatus != tenant.KYCPending {
			st := tenant.KYCPending
			if _, _, err := tenant.ApplyKYC(ctx, tx, tenantID, tenant.KYCChange{Status: &st}, now); err != nil {
				return err
			}
			if c.person != nil && c.person.Status == subjectRejected {
				if _, err := tx.Exec(ctx, `UPDATE kyc_subjects SET status = 'pending', updated_at = $2 WHERE id = $1`, c.person.ID, now); err != nil {
					return err
				}
			}
		}
		c.p.ReviewRequestedAt, c.p.ReviewLevel, c.p.Reason, c.p.StateChangedAt = now, level, "", now
		c.p.FirstApprovalBy, c.p.FirstApprovalName, c.p.FirstApprovalAt = "", "", time.Time{}
		if err := saveProfile(ctx, tx, c.p, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, tenantID, "kyc.review_submit", map[string]any{"kycStatus": before},
			map[string]any{"level": level}); err != nil {
			return err
		}
		return s.notifyEvent(ctx, tx, tenantID, notify.KindKYCPending, titlePending, bodyPending)
	})
	if err != nil {
		return State{}, err
	}
	return s.State(ctx, tenantID)
}
