package kyc

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/tenant"
)

// Commitment is the current letter and whether the account signed it.
type Commitment struct {
	Version  string
	Text     string
	SignedAt time.Time // zero when not signed (in this version)
}

// Commitment returns the letter of the current version.
func (s *Service) Commitment(ctx context.Context, tenantID string) (Commitment, error) {
	p, err := loadProfile(ctx, s.db, tenantID, false)
	if err != nil {
		return Commitment{}, err
	}
	out := Commitment{Version: CommitmentVersion, Text: CommitmentText}
	if p.commitmentSigned() {
		out.SignedAt = p.CommitmentSignedAt
	}
	return out, nil
}

// commitmentTenant checks the account may sign and returns it.
func (s *Service) commitmentTenant(ctx context.Context, q db.Querier, tenantID string) (tenant.Record, profile, error) {
	t, err := tenant.ReadRecord(ctx, q, tenantID)
	if err != nil {
		return tenant.Record{}, profile{}, mapTenantErr(err)
	}
	if t.KYCLevel < 1 || t.KYCStatus != tenant.KYCVerified {
		return tenant.Record{}, profile{}, ErrLevel1Required
	}
	p, err := loadProfile(ctx, q, tenantID, false)
	if err != nil {
		return tenant.Record{}, profile{}, err
	}
	if p.commitmentSigned() {
		return tenant.Record{}, profile{}, ErrCommitmentSigned
	}
	return t, p, nil
}

// StartCommitment sends a one-time code to the owner's mobile (the
// account's contact mobile) to sign the letter.
func (s *Service) StartCommitment(ctx context.Context, tenantID, ip string) (notify.Challenge, error) {
	otp := s.otp()
	if otp == nil {
		return notify.Challenge{}, ErrOTPUnavailable
	}
	t, _, err := s.commitmentTenant(ctx, s.db, tenantID)
	if err != nil {
		return notify.Challenge{}, err
	}
	return otp.Start(ctx, notify.PurposeCommitment, t.ContactMobile, ip, true)
}

// CommitmentInput signs the letter.
type CommitmentInput struct {
	TenantID    string
	UserID      string
	ChallengeID string
	Code        string
	IP          string
	UserAgent   string
}

// AcceptCommitment verifies the code (notify.ErrInvalidCode,
// notify.ErrChallengeExpired, *notify.RateLimitError pass through),
// records the signature (kyc_consents) and grants level 2 when the
// automatic path is otherwise complete.
func (s *Service) AcceptCommitment(ctx context.Context, in CommitmentInput) (State, error) {
	otp := s.otp()
	if otp == nil {
		return State{}, ErrOTPUnavailable
	}
	t, _, err := s.commitmentTenant(ctx, s.db, in.TenantID)
	if err != nil {
		return State{}, err
	}
	mobile, err := otp.Verify(ctx, in.ChallengeID, notify.PurposeCommitment, in.Code)
	if err != nil {
		return State{}, err
	}
	if mobile != t.ContactMobile {
		return State{}, ErrMobileMismatch
	}
	now := s.now()
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, in.TenantID); err != nil {
			return mapTenantErr(err)
		}
		p, err := loadProfile(ctx, tx, in.TenantID, true)
		if err != nil {
			return err
		}
		if p.commitmentSigned() {
			return nil
		}
		consent, err := s.insertConsent(ctx, tx, in.TenantID, in.UserID, ConsentCommitment, CommitmentVersion, CommitmentText,
			in.IP, in.UserAgent, in.ChallengeID, now)
		if err != nil {
			return err
		}
		p.CommitmentVersion, p.CommitmentSignedAt, p.CommitmentConsent, p.StateChangedAt = CommitmentVersion, now, consent, now
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, in.TenantID, "kyc.commitment_sign", nil,
			map[string]any{"version": CommitmentVersion, "consentId": consent}); err != nil {
			return err
		}
		_, err = s.maybeLevel2(ctx, tx, in.TenantID, now)
		return err
	})
	if err != nil {
		return State{}, err
	}
	return s.State(ctx, in.TenantID)
}
