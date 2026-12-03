package lines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Line requests: a customer asks for a dedicated line or for one of its
// lines to become a service (خدماتی) line; staff follow it up with the
// operator through a checklist (docs/customer-panel-plan.md §4.2). Owner:
// portal session (messaging agent).

// Errors of line requests.
var (
	ErrRequestNotFound = errors.New("lines: line request not found") // 404 not_found
	// ErrKYCLevelRequired: line requests need KYC level 2 (409
	// kyc_level_required).
	ErrKYCLevelRequired = errors.New("lines: kyc level 2 required")
	// ErrCompanyRequired: 1000 and 3000 lines are for companies only (422
	// company_required).
	ErrCompanyRequired = errors.New("lines: company account required")
	// ErrRequestOpen: another request of the same kind is open (409
	// request_open).
	ErrRequestOpen = errors.New("lines: a request of this kind is open")
	// ErrRequestClosed: the request is approved, rejected or canceled (409
	// request_closed).
	ErrRequestClosed = errors.New("lines: line request closed")
)

// RequestInputError is a validation failure of one field (422
// validation_failed, or note_required).
type RequestInputError struct{ Field, Code, Message string }

func (e *RequestInputError) Error() string { return "lines: " + e.Field + ": " + e.Message }

// RequestKind is what is asked for.
type RequestKind string

const (
	RequestDedicated         RequestKind = "dedicated"
	RequestServiceConversion RequestKind = "service_conversion"
)

// RequestStatus is the follow-up state: submitted → in_review →
// waiting_operator → approved | rejected; the customer may cancel an open
// request.
type RequestStatus string

const (
	RequestSubmitted       RequestStatus = "submitted"
	RequestInReview        RequestStatus = "in_review"
	RequestWaitingOperator RequestStatus = "waiting_operator"
	RequestApproved        RequestStatus = "approved"
	RequestRejected        RequestStatus = "rejected"
	RequestCanceled        RequestStatus = "canceled"
)

// Open reports whether staff still work on a request in status s.
func (s RequestStatus) Open() bool {
	return s == RequestSubmitted || s == RequestInReview || s == RequestWaitingOperator
}

// Valid reports whether s is defined.
func (s RequestStatus) Valid() bool {
	return s.Open() || s == RequestApproved || s == RequestRejected || s == RequestCanceled
}

// Checklist keys (LineRequestChecklistItem.key in the portal spec).
const (
	CheckKYCLevel2        = "kyc_level2"
	CheckCompany          = "company"
	CheckCommitmentLetter = "commitment_letter"
	CheckConsentList      = "consent_list"
	CheckPromissoryNote   = "promissory_note"
	CheckEnamad           = "enamad"
	CheckOperatorApproval = "operator_approval"
)

// ChecklistKeys lists every checklist key in display order.
var ChecklistKeys = []string{CheckKYCLevel2, CheckCompany, CheckCommitmentLetter, CheckConsentList, CheckPromissoryNote,
	CheckEnamad, CheckOperatorApproval}

// Prefixes a dedicated line may be requested with.
var RequestPrefixes = []string{"1000", "2000", "3000", "9000", "5000"}

// companyPrefixes are only for companies (همراه اول accepts no individuals).
var companyPrefixes = []string{"1000", "3000"}

// ChecklistItem is one step of a request.
type ChecklistItem struct {
	Key  string `json:"key"`
	Done bool   `json:"done"`
}

// Request is a line request.
type Request struct {
	ID              string
	TenantID        string
	Kind            RequestKind
	Prefix          string
	PreferredNumber string
	LineID          string
	Note            string
	Status          RequestStatus
	AdminNote       string
	Checklist       []ChecklistItem
	CreatedBy       string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// RequestService implements line requests.
type RequestService struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	// OnUpdated, when set, runs inside the transaction in which staff change
	// a request's status (e.g. to notify the customer); an error rolls the
	// change back.
	OnUpdated func(ctx context.Context, tx pgx.Tx, before, after Request) error
}

func (s *RequestService) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now().UTC()
}

const requestCols = `id::text, tenant_id::text, kind, coalesce(prefix, ''), coalesce(preferred_number, ''),
	coalesce(line_id::text, ''), coalesce(note, ''), status, coalesce(admin_note, ''), checklist,
	coalesce(created_by::text, ''), created_at, updated_at`

func scanRequest(row pgx.Row) (Request, error) {
	var (
		r            Request
		kind, status string
		cl           []byte
	)
	if err := row.Scan(&r.ID, &r.TenantID, &kind, &r.Prefix, &r.PreferredNumber, &r.LineID, &r.Note, &status, &r.AdminNote,
		&cl, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		if db.IsNotFound(err) {
			return Request{}, ErrRequestNotFound
		}
		return Request{}, err
	}
	r.Kind, r.Status = RequestKind(kind), RequestStatus(status)
	r.Checklist = []ChecklistItem{}
	if len(cl) > 0 {
		if err := json.Unmarshal(cl, &r.Checklist); err != nil {
			return Request{}, fmt.Errorf("lines: checklist: %w", err)
		}
	}
	r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
	return r, nil
}

// getRequest loads a request; tenantID "" (staff) skips the tenant check.
func getRequest(ctx context.Context, q db.Querier, tenantID, id string, lock bool) (Request, error) {
	rid, err := uuid.Parse(id)
	if err != nil {
		return Request{}, ErrRequestNotFound
	}
	sql := `SELECT ` + requestCols + ` FROM line_requests WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := scanRequest(q.QueryRow(ctx, sql, rid))
	if err != nil {
		return Request{}, err
	}
	if tenantID != "" && r.TenantID != tenantID {
		return Request{}, ErrRequestNotFound
	}
	return r, nil
}

// Get returns a request of the tenant.
func (s *RequestService) Get(ctx context.Context, tenantID, id string) (Request, error) {
	if tenantID == "" {
		return Request{}, ErrRequestNotFound
	}
	return getRequest(ctx, s.DB, tenantID, id, false)
}

// AdminGet returns any request.
func (s *RequestService) AdminGet(ctx context.Context, id string) (Request, error) {
	return getRequest(ctx, s.DB, "", id, false)
}

// List returns the tenant's requests, newest first (bounded).
func (s *RequestService) List(ctx context.Context, tenantID string) ([]Request, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return []Request{}, nil
	}
	rows, err := s.DB.Query(ctx, `SELECT `+requestCols+` FROM line_requests WHERE tenant_id = $1
		ORDER BY created_at DESC, id DESC LIMIT 100`, tid)
	if err != nil {
		return nil, fmt.Errorf("lines: list requests: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Request, error) { return scanRequest(r) })
}

// RequestFilter narrows AdminList.
type RequestFilter struct {
	TenantID string
	Status   RequestStatus
	Kind     RequestKind
	// Open selects the open statuses (ignored with Status).
	Open bool
}

// AdminList pages every tenant's requests, newest first; after is the
// previous page's last id.
func (s *RequestService) AdminList(ctx context.Context, f RequestFilter, limit int, after string) ([]Request, string, error) {
	var tid, afterID any
	if f.TenantID != "" {
		u, err := uuid.Parse(f.TenantID)
		if err != nil {
			return []Request{}, "", nil
		}
		tid = u
	}
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidInput
		}
		afterID = u
	}
	var status, kind any
	if f.Status != "" {
		status = string(f.Status)
	}
	if f.Kind != "" {
		kind = string(f.Kind)
	}
	rows, err := s.DB.Query(ctx, `SELECT `+requestCols+` FROM line_requests
		WHERE ($1::uuid IS NULL OR tenant_id = $1) AND ($2::text IS NULL OR status = $2) AND ($3::text IS NULL OR kind = $3)
		  AND (NOT $4 OR $2::text IS NOT NULL OR status IN ('submitted', 'in_review', 'waiting_operator'))
		  AND ($5::uuid IS NULL OR (created_at, id) < (SELECT created_at, id FROM line_requests WHERE id = $5))
		ORDER BY created_at DESC, id DESC LIMIT $6`, tid, status, kind, f.Open, afterID, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("lines: list requests: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Request, error) { return scanRequest(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	if out == nil {
		out = []Request{}
	}
	return out, next, nil
}

// TenantFacts are what a request depends on about the customer account.
type TenantFacts struct {
	KYCLevel int
	Company  bool
}

// RequestInput is a new request.
type RequestInput struct {
	Kind            RequestKind
	Prefix          string
	PreferredNumber string
	LineID          string
	Note            string
	CreatedBy       string
}

// initialChecklist is the checklist of a new request: what the operator
// asks for (docs/customer-panel-plan.md §4.2), with what is already known
// ticked.
func initialChecklist(in RequestInput, f TenantFacts) []ChecklistItem {
	items := []ChecklistItem{{Key: CheckKYCLevel2, Done: f.KYCLevel >= 2}}
	needsCompany := slices.Contains(companyPrefixes, in.Prefix)
	if needsCompany || f.Company {
		items = append(items, ChecklistItem{Key: CheckCompany, Done: f.Company})
	}
	items = append(items, ChecklistItem{Key: CheckCommitmentLetter})
	if in.Kind == RequestServiceConversion {
		items = append(items, ChecklistItem{Key: CheckConsentList}, ChecklistItem{Key: CheckPromissoryNote})
		if !f.Company {
			// Individuals need a business license or eNamad (9000 lines).
			items = append(items, ChecklistItem{Key: CheckEnamad})
		}
	}
	return append(items, ChecklistItem{Key: CheckOperatorApproval})
}

// Create submits a request. A service conversion names one of the
// tenant's dedicated lines that is not a service line yet (its prefix is
// taken from the number); a dedicated line request names a prefix.
func (s *RequestService) Create(ctx context.Context, tenantID string, f TenantFacts, in RequestInput) (Request, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return Request{}, ErrRequestNotFound
	}
	if in.Kind != RequestDedicated && in.Kind != RequestServiceConversion {
		return Request{}, &RequestInputError{Field: "kind", Code: "invalid_value", Message: "unknown kind"}
	}
	if f.KYCLevel < 2 {
		return Request{}, ErrKYCLevelRequired
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 1000 {
		return Request{}, &RequestInputError{Field: "note", Code: "too_long", Message: "at most 1000 characters"}
	}
	in.PreferredNumber = strings.TrimSpace(in.PreferredNumber)
	var out Request
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var lineID any
		switch in.Kind {
		case RequestDedicated:
			if in.LineID != "" {
				return &RequestInputError{Field: "lineId", Code: "not_allowed", Message: "only for service_conversion"}
			}
			if !slices.Contains(RequestPrefixes, in.Prefix) {
				return &RequestInputError{Field: "prefix", Code: "required", Message: "choose a prefix"}
			}
			if in.PreferredNumber != "" && !strings.HasPrefix(in.PreferredNumber, in.Prefix) {
				return &RequestInputError{Field: "preferredNumber", Code: "prefix_mismatch", Message: "must start with the prefix"}
			}
		case RequestServiceConversion:
			if in.PreferredNumber != "" {
				return &RequestInputError{Field: "preferredNumber", Code: "not_allowed", Message: "only for dedicated"}
			}
			lid, err := uuid.Parse(in.LineID)
			if err != nil {
				return &RequestInputError{Field: "lineId", Code: "required", Message: "choose the line to convert"}
			}
			var (
				number, class string
				owner         *uuid.UUID
			)
			err = tx.QueryRow(ctx, `SELECT number, class, tenant_id FROM sender_lines WHERE id = $1`, lid).Scan(&number, &class, &owner)
			if db.IsNotFound(err) || (err == nil && (owner == nil || *owner != tid)) {
				return ErrRequestNotFound // not a line of this tenant
			}
			if err != nil {
				return fmt.Errorf("lines: request line: %w", err)
			}
			if Class(class) == ClassService {
				return &RequestInputError{Field: "lineId", Code: "already_service", Message: "the line is already a service line"}
			}
			lineID = lid
			if in.Prefix == "" {
				for _, p := range RequestPrefixes {
					if strings.HasPrefix(number, p) {
						in.Prefix = p
					}
				}
			}
		}
		if in.Prefix != "" && !slices.Contains(RequestPrefixes, in.Prefix) {
			return &RequestInputError{Field: "prefix", Code: "invalid_value", Message: "unknown prefix"}
		}
		if slices.Contains(companyPrefixes, in.Prefix) && !f.Company {
			return ErrCompanyRequired
		}
		cl, _ := json.Marshal(initialChecklist(in, f))
		now := s.now()
		id := ids.New()
		var by any
		if _, err := uuid.Parse(in.CreatedBy); err == nil {
			by = in.CreatedBy
		}
		_, err := tx.Exec(ctx, `INSERT INTO line_requests (id, tenant_id, kind, prefix, preferred_number, line_id, note,
			status, checklist, created_by, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, 'submitted', $8, $9, $10, $10)`,
			id, tid, string(in.Kind), nullStr(in.Prefix), nullStr(in.PreferredNumber), lineID, nullStr(in.Note), cl, by, now)
		if db.IsUniqueViolation(err, "line_requests_one_open") {
			return ErrRequestOpen
		}
		if err != nil {
			return fmt.Errorf("lines: create request: %w", err)
		}
		if out, err = getRequest(ctx, tx, "", id.String(), false); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "line_request.create", EntityType: "line_request",
			EntityID: out.ID, After: auditRequest(out), TenantID: tenantID})
	})
	return out, err
}

func auditRequest(r Request) map[string]any {
	return map[string]any{"kind": r.Kind, "prefix": r.Prefix, "preferredNumber": r.PreferredNumber, "lineId": r.LineID,
		"status": r.Status, "adminNote": r.AdminNote, "checklist": r.Checklist}
}

// Cancel withdraws an open request of the tenant (ErrRequestClosed
// otherwise).
func (s *RequestService) Cancel(ctx context.Context, tenantID, id string) (Request, error) {
	if tenantID == "" {
		return Request{}, ErrRequestNotFound
	}
	var out Request
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		r, err := getRequest(ctx, tx, tenantID, id, true)
		if err != nil {
			return err
		}
		if !r.Status.Open() {
			return ErrRequestClosed
		}
		now := s.now()
		if _, err := tx.Exec(ctx, `UPDATE line_requests SET status = 'canceled', closed_at = $2, updated_at = $2 WHERE id = $1`,
			r.ID, now); err != nil {
			return fmt.Errorf("lines: cancel request: %w", err)
		}
		if out, err = getRequest(ctx, tx, "", r.ID, false); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "line_request.cancel", EntityType: "line_request",
			EntityID: r.ID, Before: map[string]any{"status": r.Status}, After: map[string]any{"status": out.Status},
			TenantID: r.TenantID})
	})
	return out, err
}

// RequestPatch is a staff update; nil fields are unchanged. AdminNote ""
// clears it.
type RequestPatch struct {
	Status    *RequestStatus
	Checklist *[]ChecklistItem
	AdminNote *string
}

// AdminUpdate moves an open request (not to canceled, which is the
// customer's), edits its checklist or note. A closed request is
// ErrRequestClosed; rejecting needs an admin note (note_required).
func (s *RequestService) AdminUpdate(ctx context.Context, id string, p RequestPatch) (Request, error) {
	var out Request
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		before, err := getRequest(ctx, tx, "", id, true)
		if err != nil {
			return err
		}
		if !before.Status.Open() {
			return ErrRequestClosed
		}
		after := before
		if p.AdminNote != nil {
			after.AdminNote = strings.TrimSpace(*p.AdminNote)
			if utf8.RuneCountInString(after.AdminNote) > 1000 {
				return &RequestInputError{Field: "adminNote", Code: "too_long", Message: "at most 1000 characters"}
			}
		}
		if p.Checklist != nil {
			seen := map[string]bool{}
			for i, it := range *p.Checklist {
				if !slices.Contains(ChecklistKeys, it.Key) || seen[it.Key] {
					return &RequestInputError{Field: fmt.Sprintf("checklist.%d.key", i), Code: "invalid_value",
						Message: "unknown or repeated checklist key"}
				}
				seen[it.Key] = true
			}
			after.Checklist = slices.Clone(*p.Checklist)
		}
		if p.Status != nil {
			st := *p.Status
			if !st.Valid() || st == RequestCanceled {
				return &RequestInputError{Field: "status", Code: "invalid_value", Message: "staff may not set this status"}
			}
			if st == RequestRejected && len([]rune(after.AdminNote)) < 3 {
				return &RequestInputError{Field: "adminNote", Code: "note_required", Message: "explain the rejection"}
			}
			after.Status = st
		}
		now := s.now()
		var closedAt any
		if !after.Status.Open() {
			closedAt = now
		}
		cl, _ := json.Marshal(after.Checklist)
		if _, err := tx.Exec(ctx, `UPDATE line_requests SET status = $2, admin_note = $3, checklist = $4, closed_at = $5,
			updated_at = $6 WHERE id = $1`, before.ID, string(after.Status), nullStr(after.AdminNote), cl, closedAt, now); err != nil {
			return fmt.Errorf("lines: update request: %w", err)
		}
		if out, err = getRequest(ctx, tx, "", before.ID, false); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, now, audit.Entry{Action: "line_request.update", EntityType: "line_request",
			EntityID: out.ID, Before: auditRequest(before), After: auditRequest(out), TenantID: out.TenantID}); err != nil {
			return err
		}
		if s.OnUpdated != nil {
			return s.OnUpdated(ctx, tx, before, out)
		}
		return nil
	})
	return out, err
}
