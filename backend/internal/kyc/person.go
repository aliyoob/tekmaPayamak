package kyc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/tenant"
)

// PersonInput is a level-1 submission (submitKycPerson).
type PersonInput struct {
	TenantID     string
	UserID       string
	NationalCode string
	BirthDate    string // Jalali YYYY/MM/DD
	PostalCode   string
	IP           string
	UserAgent    string
}

// validPostalCode: 10 digits.
func validPostalCode(s string) bool { return len(s) == 10 && allDigits(s) }

// SubmitPerson records the consent and the person of the account (the
// holder of an individual account, the representative of a company
// account) and starts the level-1 checks in the background: the tenant's
// KYC status becomes checking (or pending when no inquiry adapter is
// configured: manual review).
func (s *Service) SubmitPerson(ctx context.Context, in PersonInput) (State, error) {
	now := s.now()
	code := NormalizeDigits(in.NationalCode)
	if !ValidNationalCode(code) {
		return State{}, ErrInvalidNationalCode
	}
	birth, ok := ParseBirthDate(in.BirthDate, now)
	if !ok {
		return State{}, ErrInvalidBirthDate
	}
	if AgeOn(birth, now) < MinimumAge {
		return State{}, ErrUnderAge
	}
	postal := NormalizeDigits(in.PostalCode)
	if !validPostalCode(postal) {
		return State{}, ErrInvalidPostalCode
	}
	codeHash, err := s.NationalCodeHash(ctx, code)
	if err != nil {
		return State{}, err
	}
	inputHash, err := s.hash(ctx, "person", code, birth.String(), postal)
	if err != nil {
		return State{}, err
	}
	_, canCheck := s.inq.(CivilRegistryInquirer)

	id := ids.NewString()
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, in.TenantID)
		if err != nil {
			return mapTenantErr(err)
		}
		if t.KYCLevel >= 1 && t.KYCStatus == tenant.KYCVerified {
			return ErrAlreadyVerified
		}
		if t.KYCStatus == tenant.KYCChecking {
			return ErrInProgress
		}
		p, err := loadProfile(ctx, tx, t.ID, true)
		if err != nil {
			return err
		}
		if !p.ReviewRequestedAt.IsZero() {
			return ErrInReview
		}
		if err := s.checkAttempts(ctx, tx, t.ID, codeHash, now); err != nil {
			return err
		}
		consent, err := s.insertConsent(ctx, tx, t.ID, in.UserID, ConsentInquiry, InquiryConsentVersion, InquiryConsentText, in.IP, in.UserAgent, "", now)
		if err != nil {
			return err
		}
		role := "holder"
		if t.Type == tenant.TypeCompany {
			role = "representative"
		}
		status := subjectChecking
		if !canCheck {
			status = subjectPending
		}
		x := subject{ID: id, TenantID: t.ID, Kind: "person", Role: role, Status: status, InputHash: inputHash,
			NationalCodeHash: codeHash, NationalCodeMasked: MaskNationalCode(code), Mobile: t.ContactMobile, CreatedBy: in.UserID,
			CreatedAt: now}
		if x.NationalCodeEnc, err = s.seal(code, subjectAAD(id, "national_code")); err != nil {
			return err
		}
		if x.BirthDateEnc, err = s.seal(birth.String(), subjectAAD(id, "birth_date")); err != nil {
			return err
		}
		if x.PostalCodeEnc, err = s.seal(postal, subjectAAD(id, "postal_code")); err != nil {
			return err
		}
		if p.PersonID != "" {
			if _, err := tx.Exec(ctx, `UPDATE kyc_subjects SET status = 'superseded', updated_at = $2 WHERE id = $1 AND status <> 'verified'`,
				p.PersonID, now); err != nil {
				return err
			}
		}
		if err := insertSubject(ctx, tx, x); err != nil {
			return err
		}
		p.PersonID, p.Reason, p.StateChangedAt = id, "", now
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		kyc := tenant.KYCChecking
		if !canCheck {
			kyc = tenant.KYCPending
		}
		if _, _, err := tenant.ApplyKYC(ctx, tx, t.ID, tenant.KYCChange{Status: &kyc}, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, t.ID, "kyc.person_submit", map[string]any{"kycStatus": t.KYCStatus},
			map[string]any{"kycStatus": kyc, "subjectId": id, "nationalCode": x.NationalCodeMasked, "consentId": consent,
				"consentVersion": InquiryConsentVersion}); err != nil {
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

// checkAttempts enforces Options.AttemptsPerDay per account and per
// national code (any account) over the last 24 hours.
func (s *Service) checkAttempts(ctx context.Context, q db.Querier, tenantID, codeHash string, now time.Time) error {
	since := now.Add(-24 * time.Hour)
	var n int
	var oldest *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), min(created_at) FROM kyc_subjects
		WHERE kind = 'person' AND created_at > $3 AND (tenant_id = $1 OR national_code_hash = $2)`,
		tenantID, codeHash, since).Scan(&n, &oldest); err != nil {
		return err
	}
	if n < s.opts.AttemptsPerDay {
		return nil
	}
	retry := time.Hour
	if oldest != nil {
		retry = oldest.Add(24 * time.Hour).Sub(now)
	}
	return &LimitError{Code: CodeAttemptsExceeded, RetryAfter: retry}
}

// attemptsLeft is the automatic level-1 attempts the account has left.
func (s *Service) attemptsLeft(ctx context.Context, q db.Querier, tenantID string, now time.Time) (int, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM kyc_subjects WHERE tenant_id = $1 AND kind = 'person' AND created_at > $2`,
		tenantID, now.Add(-24*time.Hour)).Scan(&n); err != nil {
		return 0, err
	}
	return max(0, s.opts.AttemptsPerDay-n), nil
}

func (s *Service) insertConsent(ctx context.Context, tx pgx.Tx, tenantID, userID, kind, version, text, ip, ua, challengeID string, now time.Time) (string, error) {
	id := ids.NewString()
	_, err := tx.Exec(ctx, `INSERT INTO kyc_consents (id, tenant_id, user_id, kind, version, text_sha256, ip, user_agent, otp_challenge_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, tenantID, nullUUID(userID), kind, version, textHash(text), nullStr(ip), nullStr(ua), nullUUID(challengeID), now)
	return id, err
}

// LookupPostal resolves a postal code for the customer to confirm
// (Options.PostalLookupsPerHour per account). ErrInquiryUnavailable when
// no adapter can; ErrPostalInvalid for an unknown code.
func (s *Service) LookupPostal(ctx context.Context, tenantID, postalCode string) (Address, error) {
	postal := NormalizeDigits(postalCode)
	if !validPostalCode(postal) {
		return Address{}, ErrInvalidPostalCode
	}
	pi, ok := s.inq.(PostalInquirer)
	if !ok {
		return Address{}, ErrInquiryUnavailable
	}
	now := s.now()
	var n int
	var oldest *time.Time
	if err := s.db.QueryRow(ctx, `SELECT count(*), min(created_at) FROM kyc_checks WHERE tenant_id = $1 AND kind = 'postal'
		AND subject_id IS NULL AND created_at > $2`, tenantID, now.Add(-time.Hour)).Scan(&n, &oldest); err != nil {
		return Address{}, err
	}
	if n >= s.opts.PostalLookupsPerHour {
		retry := time.Minute
		if oldest != nil {
			retry = oldest.Add(time.Hour).Sub(now)
		}
		return Address{}, &LimitError{Code: CodeRateLimited, RetryAfter: retry}
	}
	inputHash, err := s.hash(ctx, "postal", postal)
	if err != nil {
		return Address{}, err
	}
	var addr Address
	res, err := s.inquire(ctx, tenantID, "", CheckPostal, inputHash, &addr, func(ctx context.Context) (any, Reason, error) {
		a, err := pi.PostalAddress(ctx, postal)
		return a, "", err
	})
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return Address{}, &ProviderError{Err: e}
		}
		return Address{}, err
	}
	if res.Outcome != outcomePass {
		return Address{}, ErrPostalInvalid
	}
	addr.PostalCode = postal
	return addr, nil
}

// ---------------------------------------------------------------- checks (job)

// personResult is what the person checks found.
type personResult struct {
	outcome string // outcomePass | outcomeFail (rejected) | outcomeReview (pending)
	reason  Reason
	person  Person
	address Address
}

// runPersonChecks runs postal, civil registry and Shahkar for x (cheapest
// first; the cache makes a resubmission free for unchanged parts). It
// returns a temporary *Error when a provider is unavailable.
func (s *Service) runPersonChecks(ctx context.Context, x subject) (personResult, error) {
	sec, err := s.openPerson(x)
	if err != nil {
		return personResult{}, err
	}
	birthT, err := jalali.Parse(sec.BirthDate)
	if err != nil {
		return personResult{}, fmt.Errorf("kyc: stored birth date: %w", err)
	}
	birth := jalali.FromTime(birthT)
	var res personResult

	if pi, ok := s.inq.(PostalInquirer); ok {
		h, err := s.hash(ctx, "postal", sec.PostalCode)
		if err != nil {
			return res, err
		}
		o, err := s.inquire(ctx, x.TenantID, x.ID, CheckPostal, h, &res.address, func(ctx context.Context) (any, Reason, error) {
			a, err := pi.PostalAddress(ctx, sec.PostalCode)
			return a, "", err
		})
		if err != nil {
			return res, err
		}
		if o.Outcome != outcomePass {
			return personResult{outcome: o.Outcome, reason: orReason(o.Reason, ReasonPostalInvalid)}, nil
		}
		res.address.PostalCode = sec.PostalCode
	}

	cr, ok := s.inq.(CivilRegistryInquirer)
	if !ok {
		return personResult{outcome: outcomeReview, reason: ReasonProviderUnavailable, address: res.address}, nil
	}
	h, err := s.hash(ctx, "civil_registry", sec.NationalCode, birth.String())
	if err != nil {
		return res, err
	}
	o, err := s.inquire(ctx, x.TenantID, x.ID, CheckCivilRegistry, h, &res.person, func(ctx context.Context) (any, Reason, error) {
		p, err := cr.PersonIdentity(ctx, sec.NationalCode, birth)
		if err == nil && !p.Alive {
			return p, ReasonDeceased, nil
		}
		return p, "", err
	})
	if err != nil {
		return res, err
	}
	if o.Outcome != outcomePass {
		return personResult{outcome: o.Outcome, reason: orReason(o.Reason, ReasonIdentityMismatch), address: res.address}, nil
	}

	sh, ok := s.inq.(ShahkarInquirer)
	if !ok {
		res.outcome, res.reason = outcomeReview, ReasonProviderUnavailable
		return res, nil
	}
	h, err = s.hash(ctx, "shahkar", sec.NationalCode, x.Mobile)
	if err != nil {
		return res, err
	}
	o, err = s.inquire(ctx, x.TenantID, x.ID, CheckShahkar, h, nil, func(ctx context.Context) (any, Reason, error) {
		m, err := sh.MobileOwnership(ctx, sec.NationalCode, x.Mobile)
		if err == nil && !m.Matched {
			return m, ReasonShahkarMismatch, nil
		}
		return m, "", err
	})
	if err != nil {
		return res, err
	}
	if o.Outcome != outcomePass {
		// A mismatch is not a rejection: the customer may continue on the
		// manual path (documents + review) or sign up with their own mobile.
		res.outcome, res.reason = outcomeReview, orReason(o.Reason, ReasonShahkarMismatch)
		return res, nil
	}
	res.outcome = outcomePass
	return res, nil
}

func orReason(r, def Reason) Reason {
	if r == "" {
		return def
	}
	return r
}

// finishPerson applies the result of the checks of person subject id:
// verified (level 1, legal name from the registry, activation), pending
// (manual review with the reason) or rejected (with the reason). It is a
// no-op when the subject is no longer checking (a retried job).
func (s *Service) finishPerson(ctx context.Context, id string, res personResult) error {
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
		var addrEnc string
		if res.address.PostalCode != "" {
			raw, _ := json.Marshal(res.address)
			if addrEnc, err = s.seal(string(raw), subjectAAD(x.ID, "address")); err != nil {
				return err
			}
			x.AddressEnc = addrEnc
		}
		if n := res.person.FullName(); n != "" {
			x.FullName = n
		}
		x.Reason = res.reason
		ch := tenant.KYCChange{}
		var kind notify.Kind
		var title, body string
		switch res.outcome {
		case outcomePass:
			x.Status, x.VerifiedAt, x.Reason = subjectVerified, now, ""
			st, level := tenant.KYCVerified, max(t.KYCLevel, 1)
			ch.Status, ch.Level, ch.Activate = &st, &level, !s.opts.NoAutoActivate
			if t.Type == tenant.TypeIndividual {
				name := x.FullName
				ch.LegalName = &name
				if res.address.PostalCode != "" {
					addr, pc := res.address.String(), res.address.PostalCode
					ch.RegisteredAddress, ch.PostalCode = &addr, &pc
				}
			}
			p.Reason = ""
			kind, title, body = notify.KindKYCVerified, titleVerified1, bodyVerified1
		case outcomeReview:
			x.Status = subjectPending
			st := tenant.KYCPending
			ch.Status = &st
			p.Reason = res.reason
			kind, title, body = notify.KindKYCPending, titlePending, res.reason.Text()
		default:
			x.Status = subjectRejected
			st := tenant.KYCRejected
			ch.Status = &st
			note := string(res.reason)
			ch.Note = &note
			p.Reason = res.reason
			kind, title, body = notify.KindKYCRejected, titleRejected, res.reason.Text()
		}
		p.StateChangedAt = now
		if err := updateSubject(ctx, tx, x, now); err != nil {
			return err
		}
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		before, after, err := tenant.ApplyKYC(ctx, tx, t.ID, ch, now)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, now, t.ID, "kyc.person_result",
			map[string]any{"kycStatus": before.KYCStatus, "kycLevel": before.KYCLevel, "status": before.Status},
			map[string]any{"kycStatus": after.KYCStatus, "kycLevel": after.KYCLevel, "status": after.Status, "subjectId": x.ID,
				"outcome": res.outcome, "reason": res.reason}); err != nil {
			return err
		}
		return s.notifyEvent(ctx, tx, t.ID, kind, title, body)
	})
}

// RunCheck runs the checks of a subject (the kyc.check job). A temporary
// provider failure returns an error so River retries with backoff; on the
// last attempt (final) the case goes to manual review instead
// (provider_unavailable), never to a rejection.
func (s *Service) RunCheck(ctx context.Context, subjectID string, final bool) error {
	x, err := loadSubject(ctx, s.db, subjectID, false)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if x.Status != subjectChecking {
		return nil
	}
	if _, err := s.db.Exec(ctx, `UPDATE kyc_subjects SET check_attempts = check_attempts + 1, updated_at = $2 WHERE id = $1`,
		x.ID, s.now()); err != nil {
		return err
	}
	if x.Kind == "company" {
		res, err := s.runCompanyChecks(ctx, x)
		if err != nil {
			if e := (*Error)(nil); errors.As(err, &e) && e.Temporary() {
				if !final {
					return err
				}
				return s.finishCompany(ctx, x.ID, companyResult{outcome: outcomeReview, reason: ReasonProviderUnavailable})
			}
			return err
		}
		return s.finishCompany(ctx, x.ID, res)
	}
	res, err := s.runPersonChecks(ctx, x)
	if err != nil {
		if e := (*Error)(nil); errors.As(err, &e) && e.Temporary() {
			if !final {
				return err
			}
			return s.finishPerson(ctx, x.ID, personResult{outcome: outcomeReview, reason: ReasonProviderUnavailable, address: res.address})
		}
		return err
	}
	return s.finishPerson(ctx, x.ID, res)
}

// ---------------------------------------------------------------- job

// QueueKYC is the River queue of the inquiry jobs (worked by cmd/worker).
const QueueKYC = "kyc"

// checkMaxAttempts: about 25 minutes of retries before manual review.
const checkMaxAttempts = 6

// CheckArgs runs the checks of one subject.
type CheckArgs struct {
	SubjectID string `json:"subjectId"`
}

// Kind implements river.JobArgs.
func (CheckArgs) Kind() string { return "kyc.check" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (CheckArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueKYC, MaxAttempts: checkMaxAttempts}
}

// CheckWorker works CheckArgs.
type CheckWorker struct {
	river.WorkerDefaults[CheckArgs]
	S *Service
}

// Work runs the checks; the last attempt sends the case to manual review.
func (w *CheckWorker) Work(ctx context.Context, job *river.Job[CheckArgs]) error {
	return w.S.RunCheck(ctx, job.Args.SubjectID, job.Attempt >= job.MaxAttempts)
}

// checkBackoff is the retry schedule of a temporarily failing inquiry.
var checkBackoff = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute}

// NextRetry spaces retries along checkBackoff.
func (w *CheckWorker) NextRetry(job *river.Job[CheckArgs]) time.Time {
	i := min(max(job.Attempt-1, 0), len(checkBackoff)-1)
	return time.Now().Add(checkBackoff[i])
}

// Timeout bounds one run (several inquiries).
func (w *CheckWorker) Timeout(*river.Job[CheckArgs]) time.Duration { return 2 * time.Minute }

func mapTenantErr(err error) error {
	if errors.Is(err, tenant.ErrNotFound) {
		return ErrNotFound
	}
	return err
}
