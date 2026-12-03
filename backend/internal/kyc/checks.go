package kyc

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// Check outcomes (kyc_checks.outcome).
const (
	outcomePass   = "pass"
	outcomeFail   = "fail"
	outcomeReview = "review"
	outcomeError  = "error"
)

// checkOutcome is the answer of one inquiry as the flow sees it.
type checkOutcome struct {
	Outcome string // outcomePass | outcomeFail | outcomeReview
	Reason  Reason
	Cached  bool
}

// cachedResult is what a cached check stores: the needed part of the
// answer, or the failure reason.
type cachedResult struct {
	Data   json.RawMessage `json:"data,omitempty"`
	Reason Reason          `json:"reason,omitempty"`
}

func checkAAD(kind CheckKind, inputHash string) string {
	return "kyc_checks:" + string(kind) + ":" + inputHash
}

// inquire runs one inquiry with the result cache (Options.CacheTTL): a
// definitive answer (pass or fail) for the same kind, provider and input
// is reused instead of paying for the inquiry again. call returns the
// result to keep (unmarshalled into out on a cache hit), a failure reason
// for an answer that fails the check (e.g. a Shahkar mismatch), or an
// inquiry error. Every call, cached or not, is recorded in kyc_checks.
// The returned error is a temporary *Error (retry later) or an internal
// error; permanent and review answers come back as outcomes.
func (s *Service) inquire(ctx context.Context, tenantID, subjectID string, kind CheckKind, inputHash string, out any,
	call func(ctx context.Context) (any, Reason, error)) (checkOutcome, error) {
	now := s.now()
	provider := s.provider()
	aad := checkAAD(kind, inputHash)

	var srcID uuid.UUID
	var outcome, enc string
	var reason *string
	err := s.db.QueryRow(ctx, `SELECT id, outcome, reason, coalesce(result_enc, '') FROM kyc_checks
		WHERE kind = $1 AND input_hash = $2 AND provider = $3 AND outcome IN ('pass', 'fail') AND cached_from IS NULL AND created_at > $4
		ORDER BY created_at DESC LIMIT 1`, string(kind), inputHash, provider, now.Add(-s.opts.CacheTTL)).Scan(&srcID, &outcome, &reason, &enc)
	switch {
	case err == nil:
		var cr cachedResult
		if enc != "" {
			raw, err := s.box.DecryptString(enc, aad)
			if err != nil {
				return checkOutcome{}, err
			}
			if err := json.Unmarshal([]byte(raw), &cr); err != nil {
				return checkOutcome{}, err
			}
		}
		if out != nil && len(cr.Data) > 0 {
			if err := json.Unmarshal(cr.Data, out); err != nil {
				return checkOutcome{}, err
			}
		}
		res := checkOutcome{Outcome: outcome, Reason: Reason(sval(reason)), Cached: true}
		if err := s.recordCheck(ctx, tenantID, subjectID, kind, provider, inputHash, res.Outcome, res.Reason, "", 0, srcID.String(), "", now); err != nil {
			return checkOutcome{}, err
		}
		return res, nil
	case !db.IsNotFound(err):
		return checkOutcome{}, err
	}

	result, failReason, callErr := call(ctx)
	var cost money.Rial
	if cr, ok := s.inq.(CostReporter); ok {
		cost = cr.Cost(kind)
	}
	if callErr != nil {
		e := AsError(callErr)
		retry, review, r := outcomeOf(e)
		if retry {
			if err := s.recordCheck(ctx, tenantID, subjectID, kind, provider, inputHash, outcomeError, ReasonProviderUnavailable, e.Code, 0, "", "", now); err != nil {
				return checkOutcome{}, err
			}
			return checkOutcome{}, e
		}
		res := checkOutcome{Outcome: outcomeFail, Reason: r}
		if review {
			res.Outcome = outcomeReview
		}
		sealed, err := s.sealResult(cachedResult{Reason: r}, aad)
		if err != nil {
			return checkOutcome{}, err
		}
		if err := s.recordCheck(ctx, tenantID, subjectID, kind, provider, inputHash, res.Outcome, r, e.Code, cost, "", sealed, now); err != nil {
			return checkOutcome{}, err
		}
		return res, nil
	}
	data, err := json.Marshal(result)
	if err != nil {
		return checkOutcome{}, err
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return checkOutcome{}, err
		}
	}
	res := checkOutcome{Outcome: outcomePass}
	if failReason != "" {
		res = checkOutcome{Outcome: outcomeFail, Reason: failReason}
	}
	sealed, err := s.sealResult(cachedResult{Data: data, Reason: failReason}, aad)
	if err != nil {
		return checkOutcome{}, err
	}
	if err := s.recordCheck(ctx, tenantID, subjectID, kind, provider, inputHash, res.Outcome, res.Reason, "", cost, "", sealed, now); err != nil {
		return checkOutcome{}, err
	}
	return res, nil
}

func (s *Service) sealResult(cr cachedResult, aad string) (string, error) {
	raw, err := json.Marshal(cr)
	if err != nil {
		return "", err
	}
	return s.box.EncryptString(string(raw), aad)
}

func (s *Service) recordCheck(ctx context.Context, tenantID, subjectID string, kind CheckKind, provider, inputHash, outcome string,
	reason Reason, errCode string, cost money.Rial, cachedFrom, resultEnc string, now time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO kyc_checks (id, tenant_id, subject_id, kind, provider, input_hash, outcome, reason, error_code,
			cost, cached_from, result_enc, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		ids.New(), tenantID, nullUUID(subjectID), string(kind), provider, inputHash, outcome, nullStr(string(reason)), nullStr(errCode),
		int64(cost), nullUUID(cachedFrom), nullStr(resultEnc), now)
	return err
}
