package kyc

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/tenant"
)

// Buyer is an account's invoice identity (plan §8.4).
type Buyer struct {
	Name         string
	NationalID   string // national code of a verified individual, company national id
	EconomicCode string
	Address      string
	PostalCode   string
}

// Buyer returns the invoice buyer of an account from its KYC: the legal
// name (else the account name), the verified national code (individual)
// or company national id, the economic code and registered address.
func (s *Service) Buyer(ctx context.Context, q db.Querier, tenantID string) (Buyer, error) {
	t, err := tenant.ReadRecord(ctx, q, tenantID)
	if err != nil {
		return Buyer{}, mapTenantErr(err)
	}
	b := Buyer{Name: t.LegalName, NationalID: t.NationalID, EconomicCode: t.EconomicCode, Address: t.RegisteredAddress,
		PostalCode: t.PostalCode}
	if b.Name == "" {
		b.Name = t.Name
	}
	p, err := loadProfile(ctx, q, tenantID, false)
	if err != nil {
		return Buyer{}, err
	}
	switch t.Type {
	case tenant.TypeCompany:
		c, err := loadOptionalSubject(ctx, q, p.CompanyID, false)
		if err != nil {
			return Buyer{}, err
		}
		if c != nil && c.Status == subjectVerified {
			b.NationalID = c.CompanyNationalID
		}
	default:
		x, err := loadOptionalSubject(ctx, q, p.PersonID, false)
		if err != nil {
			return Buyer{}, err
		}
		if x != nil && x.Status == subjectVerified {
			sec, err := s.openPerson(*x)
			if err != nil {
				return Buyer{}, err
			}
			b.NationalID = sec.NationalCode
		}
	}
	return b, nil
}

// MaintenanceArgs is the daily KYC housekeeping job: raw provider answers
// older than Options.RawRetention are purged and started liveness sessions
// past their expiry are closed.
type MaintenanceArgs struct{}

// Kind implements river.JobArgs.
func (MaintenanceArgs) Kind() string { return "kyc.maintenance" }

// MaintenanceWorker works MaintenanceArgs.
type MaintenanceWorker struct {
	river.WorkerDefaults[MaintenanceArgs]
	S *Service
}

// Work runs the housekeeping.
func (w *MaintenanceWorker) Work(ctx context.Context, _ *river.Job[MaintenanceArgs]) error {
	return w.S.Maintain(ctx)
}

// Timeout bounds one run.
func (w *MaintenanceWorker) Timeout(*river.Job[MaintenanceArgs]) time.Duration {
	return 5 * time.Minute
}

// Maintain purges expired raw answers and expires stale liveness sessions.
func (s *Service) Maintain(ctx context.Context) error {
	now := s.now()
	if _, err := s.db.Exec(ctx, `UPDATE kyc_checks SET raw_enc = NULL WHERE raw_enc IS NOT NULL AND created_at < $1`,
		now.Add(-s.opts.RawRetention)); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE kyc_liveness_sessions SET status = 'expired', completed_at = $1 WHERE status = 'started' AND expires_at < $1`, now)
	return err
}
