package kyc

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/tenant"
)

// Liveness session statuses (kyc_liveness_sessions.status).
const (
	SessionStarted = "started"
	SessionPassed  = "passed"
	SessionFailed  = "failed"
	SessionExpired = "expired"
)

// LivenessSession is a session as the portal sees it (LivenessSession).
type LivenessSession struct {
	ID        string
	Status    string
	Phrase    string
	ExpiresAt time.Time
	Reason    Reason
}

// File is an uploaded file (already read, at most MaxFileSize bytes).
type File struct {
	Name    string
	Content []byte
}

// MaxFileSize bounds documents and liveness recordings (10 MiB).
const MaxFileSize = 10 << 20

// StartLiveness opens a liveness session for the account's verified
// person (level 1 required; Options.LivenessPerDay per account).
func (s *Service) StartLiveness(ctx context.Context, tenantID, userID string) (LivenessSession, error) {
	lv, ok := s.inq.(LivenessVerifier)
	if !ok {
		return LivenessSession{}, ErrLivenessUnavailable
	}
	now := s.now()
	t, err := tenant.ReadRecord(ctx, s.db, tenantID)
	if err != nil {
		return LivenessSession{}, mapTenantErr(err)
	}
	if t.KYCLevel >= 2 {
		return LivenessSession{}, ErrAlreadyVerified
	}
	if t.KYCLevel < 1 || t.KYCStatus != tenant.KYCVerified {
		return LivenessSession{}, ErrLevel1Required
	}
	p, err := loadProfile(ctx, s.db, tenantID, false)
	if err != nil {
		return LivenessSession{}, err
	}
	if !p.LivenessPassedAt.IsZero() {
		return LivenessSession{}, ErrLivenessPassed
	}
	person, err := loadOptionalSubject(ctx, s.db, p.PersonID, false)
	if err != nil {
		return LivenessSession{}, err
	}
	if person == nil || person.Status != subjectVerified {
		// Verified by an admin before levels existed: no checked person.
		return LivenessSession{}, ErrLivenessUnavailable
	}
	var n int
	var oldest *time.Time
	if err := s.db.QueryRow(ctx, `SELECT count(*), min(created_at) FROM kyc_liveness_sessions WHERE tenant_id = $1 AND created_at > $2`,
		tenantID, now.Add(-24*time.Hour)).Scan(&n, &oldest); err != nil {
		return LivenessSession{}, err
	}
	if n >= s.opts.LivenessPerDay {
		retry := time.Hour
		if oldest != nil {
			retry = oldest.Add(24 * time.Hour).Sub(now)
		}
		return LivenessSession{}, &LimitError{Code: CodeRateLimited, RetryAfter: retry}
	}
	sec, err := s.openPerson(*person)
	if err != nil {
		return LivenessSession{}, err
	}
	bt, err := jalali.Parse(sec.BirthDate)
	if err != nil {
		return LivenessSession{}, fmt.Errorf("kyc: stored birth date: %w", err)
	}
	sess, err := lv.StartSession(ctx, sec.NationalCode, jalali.FromTime(bt))
	if err != nil {
		e := AsError(err)
		if e.Temporary() {
			return LivenessSession{}, &ProviderError{Err: e}
		}
		return LivenessSession{}, ErrLivenessUnavailable
	}
	exp := sess.ExpiresAt.UTC()
	if exp.IsZero() || exp.Before(now) {
		exp = now.Add(s.opts.LivenessTTL)
	}
	out := LivenessSession{ID: ids.NewString(), Status: SessionStarted, Phrase: sess.Phrase, ExpiresAt: exp}
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO kyc_liveness_sessions (id, tenant_id, subject_id, provider, provider_ref, phrase, status,
				expires_at, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'started', $7, $8, $9)`,
			out.ID, tenantID, person.ID, s.provider(), sess.ID, sess.Phrase, exp, nullUUID(userID), now); err != nil {
			return err
		}
		return record(ctx, tx, now, tenantID, "kyc.liveness_start", nil, map[string]any{"sessionId": out.ID})
	})
	return out, err
}

// livenessTypes are the accepted recordings (and selfies).
var livenessTypes = map[string]bool{"video/webm": true, "video/mp4": true, "image/jpeg": true, "image/png": true}

// CompleteLiveness uploads the recording of a session and asks the
// provider for the result. Passing (with the commitment signed) grants
// level 2 automatically; failing leaves the manual path (documents and
// review). ErrLivenessExpired after the session's expiry.
func (s *Service) CompleteLiveness(ctx context.Context, tenantID, sessionID string, f File) (LivenessSession, error) {
	ct, err := sniff(f.Content, livenessTypes)
	if err != nil {
		return LivenessSession{}, err
	}
	lv, ok := s.inq.(LivenessVerifier)
	if !ok {
		return LivenessSession{}, ErrLivenessUnavailable
	}
	now := s.now()
	sess, ref, err := s.loadSession(ctx, s.db, tenantID, sessionID, false)
	if err != nil {
		return LivenessSession{}, err
	}
	switch {
	case sess.Status == SessionExpired:
		return LivenessSession{}, ErrLivenessExpired
	case sess.Status != SessionStarted:
		return LivenessSession{}, ErrLivenessCompleted
	case !now.Before(sess.ExpiresAt):
		if _, err := s.db.Exec(ctx, `UPDATE kyc_liveness_sessions SET status = 'expired', completed_at = $2 WHERE id = $1 AND status = 'started'`,
			sess.ID, now); err != nil {
			return LivenessSession{}, err
		}
		return LivenessSession{}, ErrLivenessExpired
	}
	if _, err := s.db.Exec(ctx, `UPDATE kyc_liveness_sessions SET content_type = $2, size = $3, media = $4 WHERE id = $1 AND status = 'started'`,
		sess.ID, ct, int64(len(f.Content)), f.Content); err != nil {
		return LivenessSession{}, err
	}
	if sub, ok := s.inq.(LivenessMediaSubmitter); ok {
		if err := sub.SubmitMedia(ctx, ref, ct, f.Content); err != nil {
			return LivenessSession{}, s.livenessErr(err)
		}
	}
	result, err := lv.Result(ctx, ref)
	if err != nil {
		return LivenessSession{}, s.livenessErr(err)
	}
	if result.Status == LivenessPending {
		return sess, nil
	}
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, tenantID); err != nil {
			return mapTenantErr(err)
		}
		cur, _, err := s.loadSession(ctx, tx, tenantID, sessionID, true)
		if err != nil {
			return err
		}
		if cur.Status != SessionStarted {
			sess = cur
			return nil
		}
		p, err := loadProfile(ctx, tx, tenantID, true)
		if err != nil {
			return err
		}
		outcome, reason := outcomePass, Reason("")
		sess.Status = SessionPassed
		if result.Status != LivenessPassed {
			outcome, reason = outcomeFail, orReason(result.Reason, ReasonLivenessFailed)
			sess.Status, sess.Reason = SessionFailed, reason
		}
		if _, err := tx.Exec(ctx, `UPDATE kyc_liveness_sessions SET status = $2, reason = $3, completed_at = $4 WHERE id = $1`,
			sess.ID, sess.Status, nullStr(string(reason)), now); err != nil {
			return err
		}
		var cost int64
		if cr, ok := s.inq.(CostReporter); ok {
			cost = int64(cr.Cost(CheckLiveness))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO kyc_checks (id, tenant_id, subject_id, kind, provider, input_hash, outcome, reason, cost, created_at)
			SELECT $1, $2, subject_id, 'liveness', $3, $4, $5, $6, $7, $8 FROM kyc_liveness_sessions WHERE id = $9`,
			ids.New(), tenantID, s.provider(), "session:"+sess.ID, outcome, nullStr(string(reason)), cost, now, sess.ID); err != nil {
			return err
		}
		if outcome == outcomePass {
			p.LivenessPassedAt, p.LivenessSessionID = now, sess.ID
		} else {
			p.Reason = reason
		}
		p.StateChangedAt = now
		if err := saveProfile(ctx, tx, p, now); err != nil {
			return err
		}
		if err := record(ctx, tx, now, tenantID, "kyc.liveness_result", nil,
			map[string]any{"sessionId": sess.ID, "outcome": outcome, "reason": reason}); err != nil {
			return err
		}
		if outcome == outcomePass {
			_, err := s.maybeLevel2(ctx, tx, tenantID, now)
			return err
		}
		return nil
	})
	return sess, err
}

func (s *Service) livenessErr(err error) error {
	e := AsError(err)
	if e.Temporary() {
		return &ProviderError{Err: e}
	}
	return ErrLivenessUnavailable
}

// loadSession returns a session of the tenant and its provider reference.
func (s *Service) loadSession(ctx context.Context, q db.Querier, tenantID, id string, forUpdate bool) (LivenessSession, string, error) {
	sid, err := uuid.Parse(id)
	if err != nil {
		return LivenessSession{}, "", ErrNotFound
	}
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return LivenessSession{}, "", ErrNotFound
	}
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	var out LivenessSession
	var ref string
	var reason *string
	err = q.QueryRow(ctx, `SELECT id::text, status, phrase, expires_at, reason, provider_ref FROM kyc_liveness_sessions
		WHERE id = $1 AND tenant_id = $2`+lock, sid, tid).Scan(&out.ID, &out.Status, &out.Phrase, &out.ExpiresAt, &reason, &ref)
	if db.IsNotFound(err) {
		return LivenessSession{}, "", ErrNotFound
	}
	if err != nil {
		return LivenessSession{}, "", err
	}
	out.ExpiresAt, out.Reason = out.ExpiresAt.UTC(), Reason(sval(reason))
	return out, ref, nil
}

// lastLivenessFailed reports whether the account's latest completed
// session failed.
func lastLivenessFailed(ctx context.Context, q db.Querier, tenantID string) (bool, error) {
	var status string
	err := q.QueryRow(ctx, `SELECT status FROM kyc_liveness_sessions WHERE tenant_id = $1 AND status IN ('passed', 'failed')
		ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&status)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return status == SessionFailed, nil
}

