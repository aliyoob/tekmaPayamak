package kyc

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/tenant"
)

// Risk flags of a case (admin queue, plan §4.8).
const (
	FlagSharedNationalCode = "shared_national_code" // the person's national code is used by another account
	FlagShahkarFailures    = "repeated_shahkar_failures"
	FlagIPBurst            = "ip_burst" // the consent IP was used by 3+ other accounts within a day
	FlagLivenessFailed     = "liveness_failed"
	FlagCompanyInactive    = "company_inactive"
)

// Queue filters (CaseFilter.Status).
const (
	FilterQueue    = "queue"     // pending KYC or a review request (default)
	FilterInReview = "in_review" // a customer review request
	FilterAll      = "all"
)

// CaseFilter narrows ListCases.
type CaseFilter struct {
	// Status: FilterQueue (default), FilterInReview, FilterAll or a
	// tenant.KYCStatus.
	Status      string
	Level       *int
	AccountType tenant.Type
	Flag        string
}

// CaseSummary is one row of the admin queue.
type CaseSummary struct {
	TenantID        string
	TenantName      string
	AccountType     tenant.Type
	TenantStatus    tenant.Status
	KYCStatus       tenant.KYCStatus
	KYCLevel        int
	ReviewRequested bool
	ReviewLevel     int
	WaitingSince    time.Time
	Reason          Reason
	FirstApprovalBy string // four-eyes: the admin who approved first ("" = none)
	RiskFlags       []string
}

// riskSQL computes the flags of tenant t with profile p.
const riskSQL = `
	EXISTS (SELECT 1 FROM kyc_subjects a JOIN kyc_subjects b ON b.national_code_hash = a.national_code_hash AND b.tenant_id <> a.tenant_id
	        WHERE a.id = p.person_id),
	(SELECT count(*) FROM kyc_checks c WHERE c.tenant_id = t.id AND c.kind = 'shahkar' AND c.outcome = 'fail') >= 2,
	(SELECT count(DISTINCT c2.tenant_id) FROM kyc_consents c1 JOIN kyc_consents c2 ON c2.ip = c1.ip AND c2.tenant_id <> c1.tenant_id
	        AND c2.created_at BETWEEN c1.created_at - interval '1 day' AND c1.created_at + interval '1 day'
	  WHERE c1.tenant_id = t.id) >= 3,
	EXISTS (SELECT 1 FROM kyc_liveness_sessions l WHERE l.tenant_id = t.id AND l.status = 'failed'),
	EXISTS (SELECT 1 FROM kyc_subjects cs WHERE cs.id = p.company_id AND cs.reason = 'company_inactive')`

const caseCols = `t.id, t.name, t.type, t.status, t.kyc_status, t.kyc_level, p.review_requested_at, coalesce(p.review_level, 0),
	coalesce(p.reason, ''), coalesce(p.review_requested_at, p.state_changed_at, t.updated_at), coalesce(p.first_approval_by::text, ''),` + riskSQL

func scanCase(row pgx.Row) (CaseSummary, error) {
	var c CaseSummary
	var id uuid.UUID
	var typ, st, kyc, reason string
	var level int16
	var review *time.Time
	var reviewLevel int16
	var f [5]bool
	if err := row.Scan(&id, &c.TenantName, &typ, &st, &kyc, &level, &review, &reviewLevel, &reason, &c.WaitingSince,
		&c.FirstApprovalBy, &f[0], &f[1], &f[2], &f[3], &f[4]); err != nil {
		if db.IsNotFound(err) {
			return CaseSummary{}, ErrNotFound
		}
		return CaseSummary{}, err
	}
	c.TenantID, c.AccountType, c.TenantStatus, c.KYCStatus, c.KYCLevel = id.String(), tenant.Type(typ), tenant.Status(st), tenant.KYCStatus(kyc), int(level)
	c.ReviewRequested, c.ReviewLevel, c.Reason, c.WaitingSince = review != nil, int(reviewLevel), Reason(reason), c.WaitingSince.UTC()
	c.RiskFlags = []string{}
	for i, name := range []string{FlagSharedNationalCode, FlagShahkarFailures, FlagIPBurst, FlagLivenessFailed, FlagCompanyInactive} {
		if f[i] {
			c.RiskFlags = append(c.RiskFlags, name)
		}
	}
	return c, nil
}

// ListCases returns the KYC queue, longest waiting first. cursor is the
// previous page's next value.
func (s *Service) ListCases(ctx context.Context, f CaseFilter, limit int, cursor string) ([]CaseSummary, string, error) {
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	switch f.Status {
	case "", FilterQueue:
		where = append(where, "(t.kyc_status = 'pending' OR p.review_requested_at IS NOT NULL)")
	case FilterInReview:
		where = append(where, "p.review_requested_at IS NOT NULL")
	case FilterAll:
	default:
		if !tenant.KYCStatus(f.Status).Valid() {
			return nil, "", ErrInvalidDecision
		}
		where = append(where, "t.kyc_status = "+arg(f.Status))
	}
	if f.Level != nil {
		where = append(where, "t.kyc_level = "+arg(*f.Level))
	}
	if f.AccountType != "" {
		where = append(where, "t.type = "+arg(string(f.AccountType)))
	}
	if cursor != "" {
		ts, id, ok := strings.Cut(cursor, "|")
		n, err := strconv.ParseInt(ts, 10, 64)
		if _, perr := uuid.Parse(id); !ok || err != nil || perr != nil {
			return nil, "", ErrInvalidDecision
		}
		where = append(where, "(coalesce(p.review_requested_at, p.state_changed_at, t.updated_at), t.id) > ("+
			arg(time.Unix(0, n).UTC())+"::timestamptz, "+arg(id)+"::uuid)")
	}
	q := `SELECT ` + caseCols + ` FROM tenants t LEFT JOIN kyc_profiles p ON p.tenant_id = t.id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += ` ORDER BY coalesce(p.review_requested_at, p.state_changed_at, t.updated_at), t.id`
	// The flag filter runs on the computed flags: scan up to 4 pages and
	// continue after the last row scanned when they held too few matches.
	scan := limit * 4
	rows, err := s.db.Query(ctx, q+` LIMIT `+arg(scan+1), args...)
	if err != nil {
		return nil, "", err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CaseSummary, error) { return scanCase(r) })
	if err != nil {
		return nil, "", err
	}
	var out []CaseSummary
	for _, c := range all {
		if f.Flag != "" && !containsStr(c.RiskFlags, f.Flag) {
			continue
		}
		out = append(out, c)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		next = strconv.FormatInt(last.WaitingSince.UnixNano(), 10) + "|" + last.TenantID
	} else if len(all) > scan {
		last := all[len(all)-1]
		next = strconv.FormatInt(last.WaitingSince.UnixNano(), 10) + "|" + last.TenantID
	}
	return out, next, nil
}

func containsStr(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// PersonDetail is the checked person with the decrypted identity (admins
// with tenants.kyc; every view is audited).
type PersonDetail struct {
	SubjectID    string
	Role         string
	Status       string
	Reason       Reason
	NationalCode string
	BirthDate    string
	FullName     string
	Mobile       string
	Address      *Address
	CreatedAt    time.Time
	VerifiedAt   time.Time
}

// CompanyDetail is the registered company.
type CompanyDetail struct {
	SubjectID          string
	Status             string
	Reason             Reason
	NationalID         string
	Name               string
	RegistrationNumber string
	CompanyStatus      string
	EconomicCode       string
	Address            string
	PostalCode         string
	SignatoryMatch     *bool
	CreatedAt          time.Time
	VerifiedAt         time.Time
}

// CheckRecord is one inquiry of a case.
type CheckRecord struct {
	ID        string
	SubjectID string
	Kind      CheckKind
	Provider  string
	Outcome   string
	Reason    Reason
	ErrorCode string
	Cost      int64
	Cached    bool
	CreatedAt time.Time
}

// LivenessRecord is one liveness session of a case.
type LivenessRecord struct {
	ID          string
	Status      string
	Reason      Reason
	ContentType string
	Size        int64
	CreatedAt   time.Time
	CompletedAt time.Time
}

// ConsentRecord is one accepted text.
type ConsentRecord struct {
	ID        string
	Kind      string
	Version   string
	IP        string
	UserAgent string
	CreatedAt time.Time
}

// ReviewRecord is one admin decision.
type ReviewRecord struct {
	ID        string
	AdminID   string
	AdminName string
	Decision  string
	Level     int
	Reason    Reason
	Note      string
	CreatedAt time.Time
}

// HistoryEntry is one audited KYC change of the account.
type HistoryEntry struct {
	Action    string
	ActorType string
	ActorName string
	After     json.RawMessage
	CreatedAt time.Time
}

// Case is the full KYC file of an account (admin case page).
type Case struct {
	CaseSummary
	ContactMobile      string
	LegalName          string
	Person             *PersonDetail
	Company            *CompanyDetail
	CommitmentVersion  string
	CommitmentSignedAt time.Time
	LivenessPassedAt   time.Time
	Checks             []CheckRecord
	Documents          []Document
	Liveness           []LivenessRecord
	Consents           []ConsentRecord
	Reviews            []ReviewRecord
	History            []HistoryEntry
}

// Case returns the account's KYC file and audits the view (it shows the
// decrypted national code).
func (s *Service) Case(ctx context.Context, tenantID string) (Case, error) {
	var out Case
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if out, err = s.loadFullCase(ctx, tx, tenantID); err != nil {
			return err
		}
		return record(ctx, tx, s.now(), tenantID, "kyc.case_view", nil, nil)
	})
	return out, err
}

func (s *Service) loadFullCase(ctx context.Context, q db.Querier, tenantID string) (Case, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return Case{}, ErrNotFound
	}
	sum, err := scanCase(q.QueryRow(ctx, `SELECT `+caseCols+` FROM tenants t LEFT JOIN kyc_profiles p ON p.tenant_id = t.id WHERE t.id = $1`, tenantID))
	if err != nil {
		return Case{}, err
	}
	c, err := s.loadCase(ctx, q, tenantID)
	if err != nil {
		return Case{}, err
	}
	out := Case{CaseSummary: sum, ContactMobile: c.t.ContactMobile, LegalName: c.t.LegalName, Documents: c.docs,
		CommitmentSignedAt: c.p.CommitmentSignedAt, LivenessPassedAt: c.p.LivenessPassedAt}
	if !c.p.CommitmentSignedAt.IsZero() {
		out.CommitmentVersion = c.p.CommitmentVersion
	}
	if out.Documents == nil {
		out.Documents = []Document{}
	}
	if c.person != nil {
		sec, err := s.openPerson(*c.person)
		if err != nil {
			return Case{}, err
		}
		out.Person = &PersonDetail{SubjectID: c.person.ID, Role: c.person.Role, Status: c.person.Status, Reason: c.person.Reason,
			NationalCode: sec.NationalCode, BirthDate: sec.BirthDate, FullName: c.person.FullName, Mobile: c.person.Mobile,
			Address: sec.Address, CreatedAt: c.person.CreatedAt, VerifiedAt: c.person.VerifiedAt}
	}
	if x := c.company; x != nil {
		out.Company = &CompanyDetail{SubjectID: x.ID, Status: x.Status, Reason: x.Reason, NationalID: x.CompanyNationalID, Name: x.CompanyName,
			RegistrationNumber: x.RegistrationNumber, CompanyStatus: x.CompanyStatus, EconomicCode: x.EconomicCode,
			Address: x.RegisteredAddress, PostalCode: x.RegisteredPostalCode, SignatoryMatch: x.SignatoryMatch,
			CreatedAt: x.CreatedAt, VerifiedAt: x.VerifiedAt}
	}

	rows, err := q.Query(ctx, `SELECT id::text, coalesce(subject_id::text, ''), kind, provider, outcome, coalesce(reason, ''),
			coalesce(error_code, ''), cost, cached_from IS NOT NULL, created_at
		FROM kyc_checks WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC LIMIT 200`, tenantID)
	if err != nil {
		return Case{}, err
	}
	if out.Checks, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CheckRecord, error) {
		var x CheckRecord
		var kind, reason string
		err := r.Scan(&x.ID, &x.SubjectID, &kind, &x.Provider, &x.Outcome, &reason, &x.ErrorCode, &x.Cost, &x.Cached, &x.CreatedAt)
		x.Kind, x.Reason, x.CreatedAt = CheckKind(kind), Reason(reason), x.CreatedAt.UTC()
		return x, err
	}); err != nil {
		return Case{}, err
	}

	rows, err = q.Query(ctx, `SELECT id::text, status, coalesce(reason, ''), coalesce(content_type, ''), coalesce(size, 0), created_at, completed_at
		FROM kyc_liveness_sessions WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 50`, tenantID)
	if err != nil {
		return Case{}, err
	}
	if out.Liveness, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LivenessRecord, error) {
		var x LivenessRecord
		var reason string
		var done *time.Time
		err := r.Scan(&x.ID, &x.Status, &reason, &x.ContentType, &x.Size, &x.CreatedAt, &done)
		x.Reason, x.CreatedAt, x.CompletedAt = Reason(reason), x.CreatedAt.UTC(), tval(done)
		return x, err
	}); err != nil {
		return Case{}, err
	}

	rows, err = q.Query(ctx, `SELECT id::text, kind, version, coalesce(ip, ''), coalesce(user_agent, ''), created_at
		FROM kyc_consents WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 100`, tenantID)
	if err != nil {
		return Case{}, err
	}
	if out.Consents, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ConsentRecord, error) {
		var x ConsentRecord
		err := r.Scan(&x.ID, &x.Kind, &x.Version, &x.IP, &x.UserAgent, &x.CreatedAt)
		x.CreatedAt = x.CreatedAt.UTC()
		return x, err
	}); err != nil {
		return Case{}, err
	}

	rows, err = q.Query(ctx, `SELECT id::text, coalesce(admin_id::text, ''), coalesce(admin_name, ''), decision, coalesce(level, 0),
			coalesce(reason, ''), coalesce(note, ''), created_at
		FROM kyc_reviews WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 100`, tenantID)
	if err != nil {
		return Case{}, err
	}
	if out.Reviews, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReviewRecord, error) {
		var x ReviewRecord
		var reason string
		var level int16
		err := r.Scan(&x.ID, &x.AdminID, &x.AdminName, &x.Decision, &level, &reason, &x.Note, &x.CreatedAt)
		x.Level, x.Reason, x.CreatedAt = int(level), Reason(reason), x.CreatedAt.UTC()
		return x, err
	}); err != nil {
		return Case{}, err
	}

	rows, err = q.Query(ctx, `SELECT action, actor_type, coalesce(actor_name, ''), coalesce(after, 'null'::jsonb), created_at FROM audit_logs
		WHERE tenant_id = $1 AND (action LIKE 'kyc.%' OR action LIKE 'tenant.kyc%') AND action NOT IN ('kyc.case_view', 'kyc.document_view',
			'kyc.liveness_view')
		ORDER BY created_at DESC, id DESC LIMIT 100`, tenantID)
	if err != nil {
		return Case{}, err
	}
	if out.History, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (HistoryEntry, error) {
		var x HistoryEntry
		var after []byte
		err := r.Scan(&x.Action, &x.ActorType, &x.ActorName, &after, &x.CreatedAt)
		x.After, x.CreatedAt = json.RawMessage(after), x.CreatedAt.UTC()
		return x, err
	}); err != nil {
		return Case{}, err
	}
	return out, nil
}

// DocumentContent returns a document with its content and audits the view.
func (s *Service) DocumentContent(ctx context.Context, tenantID, docID string) (Document, []byte, error) {
	var d tenant.KYCDocument
	var content []byte
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if d, content, err = tenant.KYCDocumentContent(ctx, tx, tenantID, docID); err != nil {
			if errors.Is(err, tenant.ErrDocumentNotFound) || errors.Is(err, tenant.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		return record(ctx, tx, s.now(), tenantID, "kyc.document_view", nil, map[string]any{"documentId": d.ID, "type": d.Type,
			"fileName": d.FileName})
	})
	return toDocument(d), content, err
}

// LivenessMedia returns a session's recording and audits the view.
func (s *Service) LivenessMedia(ctx context.Context, tenantID, sessionID string) (string, []byte, error) {
	var ct string
	var media []byte
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		sess, _, err := s.loadSession(ctx, tx, tenantID, sessionID, false)
		if err != nil {
			return err
		}
		var ctp *string
		if err := tx.QueryRow(ctx, `SELECT content_type, media FROM kyc_liveness_sessions WHERE id = $1`, sess.ID).Scan(&ctp, &media); err != nil {
			return err
		}
		if ctp == nil || len(media) == 0 {
			return ErrNotFound
		}
		ct = *ctp
		return record(ctx, tx, s.now(), tenantID, "kyc.liveness_view", nil, map[string]any{"sessionId": sess.ID})
	})
	return ct, media, err
}

// ReviewDocument accepts or rejects a pending document (reject needs a
// reason code).
func (s *Service) ReviewDocument(ctx context.Context, tenantID, docID string, accept bool, reason Reason, adminID string) (Document, error) {
	if !accept && !reason.Valid() {
		return Document{}, ErrInvalidDecision
	}
	if accept {
		reason = ""
	}
	now := s.now()
	var out Document
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, tenantID); err != nil {
			return mapTenantErr(err)
		}
		d, err := tenant.GetKYCDocument(ctx, tx, tenantID, docID, true)
		if errors.Is(err, tenant.ErrDocumentNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if d.Status != tenant.DocumentPending {
			return ErrAlreadyReviewed
		}
		status := tenant.DocumentAccepted
		if !accept {
			status = tenant.DocumentRejected
		}
		nd, err := tenant.SetKYCDocumentStatus(ctx, tx, tenantID, docID, status, string(reason), adminID, now)
		if err != nil {
			return err
		}
		out = toDocument(nd)
		if err := record(ctx, tx, now, tenantID, "kyc.document_review", map[string]any{"documentId": d.ID, "status": d.Status},
			map[string]any{"documentId": d.ID, "type": d.Type, "status": status, "reason": reason}); err != nil {
			return err
		}
		if !accept {
			return s.notifyEvent(ctx, tx, tenantID, notify.KindKYCRejected, titleDocRejected, reason.Text())
		}
		return nil
	})
	return out, err
}

// Decision is an admin's decision on a case.
type Decision struct {
	TenantID  string
	AdminID   string
	AdminName string
	Approve   bool
	Level     int    // 1 or 2 (approve)
	Reason    Reason // required to reject
	Note      string
	// LegalName sets the official name when the registry gave none (manual
	// cases without an inquiry adapter); required then for individuals.
	LegalName string
}

// DecisionResult is what a decision did.
type DecisionResult struct {
	// AwaitingSecondApproval: a company level 2 approval recorded as the
	// first of two (four-eyes); another, independent admin must approve.
	AwaitingSecondApproval bool
	Level                  int
	Status                 tenant.KYCStatus
}

// Decide approves (level 1 or 2) or rejects a case. Company level 2 needs
// two independent admins (the first approval is recorded and the second
// grants; FourEyes decides independence). Rejecting a verified account
// only declines its level-2 request (revocation is core's
// reviewTenantKyc).
func (s *Service) Decide(ctx context.Context, d Decision) (DecisionResult, error) {
	d.Note, d.LegalName = strings.TrimSpace(d.Note), strings.TrimSpace(d.LegalName)
	if d.Approve && d.Level != 1 && d.Level != 2 {
		return DecisionResult{}, ErrInvalidDecision
	}
	if !d.Approve && !d.Reason.Valid() {
		return DecisionResult{}, ErrInvalidDecision
	}
	now := s.now()
	var res DecisionResult
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, d.TenantID)
		if err != nil {
			return mapTenantErr(err)
		}
		p, err := loadProfile(ctx, tx, t.ID, true)
		if err != nil {
			return err
		}
		person, err := loadOptionalSubject(ctx, tx, p.PersonID, true)
		if err != nil {
			return err
		}
		company, err := loadOptionalSubject(ctx, tx, p.CompanyID, true)
		if err != nil {
			return err
		}
		if t.KYCStatus == tenant.KYCChecking {
			return ErrInProgress
		}
		if d.Approve {
			return s.approve(ctx, tx, d, t, &p, person, company, now, &res)
		}
		return s.reject(ctx, tx, d, t, &p, person, company, now, &res)
	})
	return res, err
}

func (s *Service) approve(ctx context.Context, tx pgx.Tx, d Decision, t tenant.Record, p *profile, person, company *subject,
	now time.Time, res *DecisionResult) error {
	verified := t.KYCStatus == tenant.KYCVerified
	if verified && t.KYCLevel >= d.Level {
		return ErrNothingToDecide
	}
	var missing []string
	needPerson := !verified || t.KYCLevel < 1
	if needPerson && (person == nil || person.Status == subjectSuperseded) {
		missing = append(missing, string(StepIdentity))
	}
	if d.Level == 2 {
		if !p.commitmentSigned() {
			missing = append(missing, string(StepCommitment))
		}
		if t.Type == tenant.TypeCompany && (company == nil || company.Status == subjectRejected || company.Status == subjectChecking ||
			company.Status == subjectSuperseded) {
			missing = append(missing, string(StepCompany))
		}
	}
	if len(missing) > 0 {
		return &IncompleteError{Missing: missing}
	}
	legalName := d.LegalName
	if legalName == "" && person != nil {
		legalName = person.FullName
	}
	if needPerson && t.Type == tenant.TypeIndividual && legalName == "" {
		return ErrLegalNameRequired
	}

	if t.Type == tenant.TypeCompany && d.Level == 2 {
		if p.FirstApprovalBy == "" {
			p.FirstApprovalBy, p.FirstApprovalName, p.FirstApprovalAt = d.AdminID, d.AdminName, now
			if err := saveProfile(ctx, tx, *p, now); err != nil {
				return err
			}
			if err := s.insertReview(ctx, tx, d, "first_approval", now); err != nil {
				return err
			}
			*res = DecisionResult{AwaitingSecondApproval: true, Level: t.KYCLevel, Status: t.KYCStatus}
			return record(ctx, tx, now, t.ID, "kyc.first_approval", nil, map[string]any{"level": 2, "note": d.Note})
		}
		if p.FirstApprovalBy == d.AdminID {
			return &FourEyesError{Link: "same_admin"}
		}
		if s.fourEyes != nil {
			if err := s.fourEyes(ctx, tx, p.FirstApprovalBy, d.AdminID); err != nil {
				return err
			}
		}
	}

	if person != nil && person.Status != subjectVerified && needPerson {
		person.Status, person.Reason, person.VerifiedAt = subjectVerified, "", now
		if person.FullName == "" {
			person.FullName = legalName
		}
		if err := updateSubject(ctx, tx, *person, now); err != nil {
			return err
		}
	}
	if company != nil && d.Level == 2 && company.Status == subjectPending {
		company.Status, company.Reason, company.VerifiedAt = subjectVerified, "", now
		if err := updateSubject(ctx, tx, *company, now); err != nil {
			return err
		}
		if err := s.applyCompanyToTenant(ctx, tx, t.ID, *company, now); err != nil {
			return err
		}
	}
	st, level := tenant.KYCVerified, max(t.KYCLevel, d.Level)
	if !verified {
		level = d.Level
	}
	ch := tenant.KYCChange{Status: &st, Level: &level, Activate: !s.opts.NoAutoActivate, ReviewedBy: d.AdminID}
	note := d.Note
	ch.Note = &note
	if t.Type == tenant.TypeIndividual && legalName != "" && (needPerson || d.LegalName != "") {
		ch.LegalName = &legalName
		if person != nil && needPerson {
			if sec, err := s.openPerson(*person); err == nil && sec.Address != nil {
				addr, pc := sec.Address.String(), sec.Address.PostalCode
				ch.RegisteredAddress, ch.PostalCode = &addr, &pc
			}
		}
	}
	before, after, err := tenant.ApplyKYC(ctx, tx, t.ID, ch, now)
	if err != nil {
		return err
	}
	p.clearReview()
	p.Reason, p.StateChangedAt = "", now
	if err := saveProfile(ctx, tx, *p, now); err != nil {
		return err
	}
	if err := s.insertReview(ctx, tx, d, "approve", now); err != nil {
		return err
	}
	*res = DecisionResult{Level: after.KYCLevel, Status: after.KYCStatus}
	if err := record(ctx, tx, now, t.ID, "kyc.approve",
		map[string]any{"kycStatus": before.KYCStatus, "kycLevel": before.KYCLevel, "status": before.Status},
		map[string]any{"kycStatus": after.KYCStatus, "kycLevel": after.KYCLevel, "status": after.Status, "note": d.Note}); err != nil {
		return err
	}
	title, body := titleVerified1, bodyVerified1
	if after.KYCLevel >= 2 {
		title, body = titleVerified2, bodyVerified2
	}
	return s.notifyEvent(ctx, tx, t.ID, notify.KindKYCVerified, title, body)
}

func (s *Service) reject(ctx context.Context, tx pgx.Tx, d Decision, t tenant.Record, p *profile, person, company *subject,
	now time.Time, res *DecisionResult) error {
	if t.KYCLevel >= 2 {
		return ErrNothingToDecide
	}
	verified := t.KYCStatus == tenant.KYCVerified
	companyPending := company != nil && company.Status == subjectPending
	if verified && p.ReviewRequestedAt.IsZero() && !companyPending {
		return ErrNothingToDecide
	}
	if !verified && t.KYCStatus == tenant.KYCNotSubmitted && person == nil {
		return ErrNothingToDecide
	}
	if companyPending {
		company.Status, company.Reason = subjectRejected, d.Reason
		if err := updateSubject(ctx, tx, *company, now); err != nil {
			return err
		}
	}
	before, after := t, t
	if !verified {
		if person != nil && (person.Status == subjectPending || person.Status == subjectChecking) {
			person.Status, person.Reason = subjectRejected, d.Reason
			if err := updateSubject(ctx, tx, *person, now); err != nil {
				return err
			}
		}
		st := tenant.KYCRejected
		note := string(d.Reason)
		if d.Note != "" {
			note += ": " + d.Note
		}
		var err error
		if before, after, err = tenant.ApplyKYC(ctx, tx, t.ID, tenant.KYCChange{Status: &st, Note: &note, ReviewedBy: d.AdminID}, now); err != nil {
			return err
		}
	}
	p.clearReview()
	p.Reason, p.StateChangedAt = d.Reason, now
	if err := saveProfile(ctx, tx, *p, now); err != nil {
		return err
	}
	if err := s.insertReview(ctx, tx, d, "reject", now); err != nil {
		return err
	}
	*res = DecisionResult{Level: after.KYCLevel, Status: after.KYCStatus}
	if err := record(ctx, tx, now, t.ID, "kyc.reject", map[string]any{"kycStatus": before.KYCStatus, "kycLevel": before.KYCLevel},
		map[string]any{"kycStatus": after.KYCStatus, "kycLevel": after.KYCLevel, "reason": d.Reason, "note": d.Note}); err != nil {
		return err
	}
	title := titleRejected
	if verified {
		title = titleLevel2Rejected
	}
	return s.notifyEvent(ctx, tx, t.ID, notify.KindKYCRejected, title, d.Reason.Text())
}

func (s *Service) insertReview(ctx context.Context, tx pgx.Tx, d Decision, decision string, now time.Time) error {
	var level any
	if d.Approve {
		level = d.Level
	}
	_, err := tx.Exec(ctx, `INSERT INTO kyc_reviews (id, tenant_id, admin_id, admin_name, decision, level, reason, note, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		ids.New(), d.TenantID, nullUUID(d.AdminID), nullStr(d.AdminName), decision, level, nullStr(string(d.Reason)), nullStr(d.Note), now)
	return err
}

// SendingSummary is the sending history of an account (export for the
// authorities).
type SendingSummary struct {
	Requests    int64
	Recipients  int64
	FirstSentAt time.Time
	LastSentAt  time.Time
	LineNumbers []string
}

// Export is the identity file of an account for the authorities (FATA,
// operators): the full case plus its sending summary.
type Export struct {
	Case
	Sending     SendingSummary
	GeneratedAt time.Time
}

// Export builds the identity file and audits it (kyc.export).
func (s *Service) Export(ctx context.Context, tenantID string) (Export, error) {
	var out Export
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		c, err := s.loadFullCase(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		out = Export{Case: c, GeneratedAt: s.now()}
		var first, last *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(recipients_total), 0), min(created_at), max(created_at),
				coalesce((SELECT array_agg(DISTINCT line_number) FROM (SELECT line_number FROM message_requests
				          WHERE tenant_id = $1 AND live GROUP BY line_number ORDER BY count(*) DESC LIMIT 20) l), '{}')
			FROM message_requests WHERE tenant_id = $1 AND live`, tenantID).
			Scan(&out.Sending.Requests, &out.Sending.Recipients, &first, &last, &out.Sending.LineNumbers); err != nil {
			return err
		}
		out.Sending.FirstSentAt, out.Sending.LastSentAt = tval(first), tval(last)
		return record(ctx, tx, out.GeneratedAt, tenantID, "kyc.export", nil, map[string]any{"checks": len(c.Checks), "documents": len(c.Documents)})
	})
	return out, err
}
