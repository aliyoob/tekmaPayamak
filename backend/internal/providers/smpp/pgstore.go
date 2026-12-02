package smpp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/providers"
)

// PGStore is the PostgreSQL Store (tables in migrations/*_smpp_*.sql).
// Queries are plain pgx: they are few and use array batches (unnest).
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore returns a Store on pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore { return &PGStore{pool: pool} }

var _ Store = (*PGStore)(nil)

// RecordSubmits implements Store.
func (s *PGStore) RecordSubmits(ctx context.Context, accountID string, msgs []SubmittedMessage) error {
	if len(msgs) == 0 {
		return nil
	}
	var (
		mIDs, mRefs, mNums, mRep []string
		mSegs                    []int16
		mAt                      []time.Time
		sMsg, sID, sSt, sRaw     []string
		sSeq                     []int16
		smscIDs                  []string
	)
	// A repeated SMSC id within the batch (an SMSC bug) keeps its last
	// occurrence, so the unique index never fails the whole batch.
	last := map[string][2]int{}
	for i, m := range msgs {
		for j, sg := range m.Segments {
			if sg.SMSCID != "" {
				last[sg.SMSCID] = [2]int{i, j}
			}
		}
	}
	at := time.Now().UTC()
	for i, m := range msgs {
		mIDs = append(mIDs, m.MessageID)
		mRefs = append(mRefs, m.ProviderRef)
		mNums = append(mNums, m.MSISDN)
		mRep = append(mRep, string(m.Reported))
		mSegs = append(mSegs, int16(len(m.Segments)))
		mAt = append(mAt, m.SubmittedAt)
		for j, sg := range m.Segments {
			id := sg.SMSCID
			if id != "" && last[id] != [2]int{i, j} {
				id = ""
			}
			if id != "" {
				smscIDs = append(smscIDs, id)
			}
			sMsg = append(sMsg, m.MessageID)
			sSeq = append(sSeq, int16(sg.Seq))
			sID = append(sID, id)
			sSt = append(sSt, string(sg.Status))
			sRaw = append(sRaw, sg.RawCode)
		}
	}
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM smpp_messages WHERE account_id = $1 AND message_id = ANY($2)`, accountID, mIDs); err != nil {
			return fmt.Errorf("smpp: replace messages: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE smpp_segments SET smsc_message_id = NULL
			  WHERE account_id = $1 AND smsc_message_id = ANY($2)`, accountID, smscIDs); err != nil {
			return fmt.Errorf("smpp: release reused smsc ids: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO smpp_messages (account_id, message_id, provider_ref, msisdn, segments, reported_status, submitted_at)
			 SELECT $1, m, r, n, sg, rep, t
			   FROM unnest($2::text[], $3::text[], $4::text[], $5::int2[], $6::text[], $7::timestamptz[])
			     AS x(m, r, n, sg, rep, t)`,
			accountID, mIDs, mRefs, mNums, mSegs, mRep, mAt); err != nil {
			return fmt.Errorf("smpp: insert messages: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO smpp_segments (account_id, message_id, seq_no, smsc_message_id, status, raw_code, updated_at)
			 SELECT $1, m, sq, NULLIF(id, ''), st, rc, $7
			   FROM unnest($2::text[], $3::int2[], $4::text[], $5::text[], $6::text[]) AS x(m, sq, id, st, rc)`,
			accountID, sMsg, sSeq, sID, sSt, sRaw, at); err != nil {
			return fmt.Errorf("smpp: insert segments: %w", err)
		}
		return nil
	})
}

// ApplyReceipt implements Store.
func (s *PGStore) ApplyReceipt(ctx context.Context, accountID string, smscIDs []string, st providers.Status, rawCode string, at time.Time) (ReceiptResult, error) {
	var res ReceiptResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var msgID string
		var seq int16
		err := tx.QueryRow(ctx,
			`SELECT message_id, seq_no FROM smpp_segments
			  WHERE account_id = $1 AND smsc_message_id = ANY($2)
			  ORDER BY array_position($2, smsc_message_id) LIMIT 1`, accountID, smscIDs).Scan(&msgID, &seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSegmentNotFound
		}
		if err != nil {
			return fmt.Errorf("smpp: find segment: %w", err)
		}
		var m SubmittedMessage
		var reported string
		if err := tx.QueryRow(ctx,
			`SELECT provider_ref, msisdn, reported_status FROM smpp_messages
			  WHERE account_id = $1 AND message_id = $2 FOR UPDATE`, accountID, msgID).
			Scan(&m.ProviderRef, &m.MSISDN, &reported); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrSegmentNotFound // deleted meanwhile (retention)
			}
			return fmt.Errorf("smpp: lock message: %w", err)
		}
		m.MessageID, m.Reported = msgID, providers.Status(reported)
		var cur string
		if err := tx.QueryRow(ctx,
			`SELECT status FROM smpp_segments WHERE account_id = $1 AND message_id = $2 AND seq_no = $3`,
			accountID, msgID, seq).Scan(&cur); err != nil {
			return fmt.Errorf("smpp: read segment: %w", err)
		}
		if providers.Status(cur).Supersedes(st) {
			if _, err := tx.Exec(ctx,
				`UPDATE smpp_segments SET status = $4, raw_code = $5, updated_at = $6
				  WHERE account_id = $1 AND message_id = $2 AND seq_no = $3`,
				accountID, msgID, seq, string(st), rawCode, at); err != nil {
				return fmt.Errorf("smpp: update segment: %w", err)
			}
		}
		rows, err := tx.Query(ctx,
			`SELECT seq_no, status, raw_code FROM smpp_segments
			  WHERE account_id = $1 AND message_id = $2 ORDER BY seq_no`, accountID, msgID)
		if err != nil {
			return fmt.Errorf("smpp: read segments: %w", err)
		}
		var segs []SegmentRecord
		for rows.Next() {
			var sg SegmentRecord
			var sq int16
			var stt string
			if err := rows.Scan(&sq, &stt, &sg.RawCode); err != nil {
				rows.Close()
				return err
			}
			sg.Seq, sg.Status = int(sq), providers.Status(stt)
			segs = append(segs, sg)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		res = aggregate(m, segs, rawCode)
		return nil
	})
	return res, err
}

// MarkReported implements Store.
func (s *PGStore) MarkReported(ctx context.Context, accountID, messageID string, from, to providers.Status) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE smpp_messages SET reported_status = $4
		  WHERE account_id = $1 AND message_id = $2 AND reported_status = $3`,
		accountID, messageID, string(from), string(to))
	return err
}

// ReportedStatus implements Store.
func (s *PGStore) ReportedStatus(ctx context.Context, accountID, messageID string) (providers.Status, error) {
	var st string
	err := s.pool.QueryRow(ctx,
		`SELECT reported_status FROM smpp_messages WHERE account_id = $1 AND message_id = $2`,
		accountID, messageID).Scan(&st)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSegmentNotFound
	}
	return providers.Status(st), err
}

// AddMOPart implements Store.
func (s *PGStore) AddMOPart(ctx context.Context, accountID string, p MOPart) ([]MOPart, bool, error) {
	var parts []MOPart
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		// Parts of one message arrive concurrently: serialize them so the
		// last one sees every other part committed (READ COMMITTED would
		// let each miss the others and none complete the message).
		key := fmt.Sprintf("smpp-mo|%s|%s|%s|%d|%d", accountID, p.Line, p.Source, p.Ref, p.Total)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
			return fmt.Errorf("smpp: lock mo message: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO smpp_mo_parts (account_id, line, source, ref, total, seq_no, coding, data, received_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT DO NOTHING`,
			accountID, p.Line, p.Source, p.Ref, p.Total, p.Seq, int16(p.Coding), p.Data, p.ReceivedAt); err != nil {
			return fmt.Errorf("smpp: insert mo part: %w", err)
		}
		rows, err := tx.Query(ctx,
			`SELECT seq_no, coding, data, received_at FROM smpp_mo_parts
			  WHERE account_id = $1 AND line = $2 AND source = $3 AND ref = $4 AND total = $5
			  ORDER BY seq_no`, accountID, p.Line, p.Source, p.Ref, p.Total)
		if err != nil {
			return fmt.Errorf("smpp: read mo parts: %w", err)
		}
		parts = nil
		for rows.Next() {
			q := MOPart{Line: p.Line, Source: p.Source, Ref: p.Ref, Total: p.Total}
			var seq, coding int16
			if err := rows.Scan(&seq, &coding, &q.Data, &q.ReceivedAt); err != nil {
				rows.Close()
				return err
			}
			q.Seq, q.Coding, q.ReceivedAt = int(seq), byte(coding), q.ReceivedAt.UTC()
			parts = append(parts, q)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, false, err
	}
	if len(parts) < p.Total {
		return nil, false, nil
	}
	return parts, true, nil
}

// DeleteMOParts implements Store.
func (s *PGStore) DeleteMOParts(ctx context.Context, accountID string, p MOPart) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM smpp_mo_parts WHERE account_id = $1 AND line = $2 AND source = $3 AND ref = $4 AND total = $5`,
		accountID, p.Line, p.Source, p.Ref, p.Total)
	return err
}

// SaveBindStatus implements Store.
func (s *PGStore) SaveBindStatus(ctx context.Context, rows []BindStatus) error {
	if len(rows) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	type key struct{ account, instance string }
	keep := map[key][2][]any{}
	for _, r := range rows {
		var lastErrAt *time.Time
		if !r.LastErrorAt.IsZero() {
			t := r.LastErrorAt
			lastErrAt = &t
		}
		b.Queue(`INSERT INTO smpp_bind_status (account_id, role, bind_index, instance, state, state_since,
			last_error, last_error_at, smsc_system, window_size, in_flight, submitted, accepted, refused,
			throttled, no_response, receipts, mo, binds, bind_errors, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
			ON CONFLICT (account_id, role, bind_index) DO UPDATE SET
			  instance = EXCLUDED.instance, state = EXCLUDED.state, state_since = EXCLUDED.state_since,
			  last_error = EXCLUDED.last_error, last_error_at = EXCLUDED.last_error_at,
			  smsc_system = EXCLUDED.smsc_system, window_size = EXCLUDED.window_size,
			  in_flight = EXCLUDED.in_flight, submitted = EXCLUDED.submitted, accepted = EXCLUDED.accepted,
			  refused = EXCLUDED.refused, throttled = EXCLUDED.throttled, no_response = EXCLUDED.no_response,
			  receipts = EXCLUDED.receipts, mo = EXCLUDED.mo, binds = EXCLUDED.binds,
			  bind_errors = EXCLUDED.bind_errors, updated_at = EXCLUDED.updated_at`,
			r.AccountID, r.Role, int16(r.Index), r.Instance, r.State, r.StateSince, r.LastError, lastErrAt,
			r.SMSCSystem, r.WindowSize, r.InFlight, r.Submitted, r.Accepted, r.Refused, r.Throttled,
			r.NoResponse, r.Receipts, r.MO, r.Binds, r.BindErrors, r.UpdatedAt)
		k := key{r.AccountID, r.Instance}
		v := keep[k]
		v[0] = append(v[0], r.Role)
		v[1] = append(v[1], int16(r.Index))
		keep[k] = v
	}
	for k, v := range keep {
		roles := make([]string, len(v[0]))
		idx := make([]int16, len(v[1]))
		for i := range v[0] {
			roles[i], idx[i] = v[0][i].(string), v[1][i].(int16)
		}
		b.Queue(`DELETE FROM smpp_bind_status
			WHERE account_id = $1 AND instance = $2
			  AND (role, bind_index) NOT IN (SELECT * FROM unnest($3::text[], $4::int2[]))`,
			k.account, k.instance, roles, idx)
	}
	return s.pool.SendBatch(ctx, b).Close()
}

// ListBindStatus implements Store.
func (s *PGStore) ListBindStatus(ctx context.Context, accountID string) ([]BindStatus, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT account_id, role, bind_index, instance, state, state_since, last_error, last_error_at,
		        smsc_system, window_size, in_flight, submitted, accepted, refused, throttled,
		        no_response, receipts, mo, binds, bind_errors, updated_at
		   FROM smpp_bind_status
		  WHERE $1 = '' OR account_id = $1
		  ORDER BY account_id, role, bind_index`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BindStatus
	for rows.Next() {
		var r BindStatus
		var idx int16
		var lastErrAt *time.Time
		if err := rows.Scan(&r.AccountID, &r.Role, &idx, &r.Instance, &r.State, &r.StateSince, &r.LastError,
			&lastErrAt, &r.SMSCSystem, &r.WindowSize, &r.InFlight, &r.Submitted, &r.Accepted, &r.Refused,
			&r.Throttled, &r.NoResponse, &r.Receipts, &r.MO, &r.Binds, &r.BindErrors, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Index = int(idx)
		r.StateSince, r.UpdatedAt = r.StateSince.UTC(), r.UpdatedAt.UTC()
		if lastErrAt != nil {
			r.LastErrorAt = lastErrAt.UTC()
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RequestRebind implements Store. The request and its audit log entry
// (actor from ctx, audit.WithActor) commit together.
func (s *PGStore) RequestRebind(ctx context.Context, r RebindRequest) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO smpp_rebind_requests (account_id, requested_at, requested_by) VALUES ($1, $2, $3)
			 ON CONFLICT (account_id) DO UPDATE SET requested_at = EXCLUDED.requested_at, requested_by = EXCLUDED.requested_by`,
			r.AccountID, r.RequestedAt, r.RequestedBy); err != nil {
			return err
		}
		return audit.Record(ctx, tx, r.RequestedAt, audit.Entry{Action: "smpp.rebind_request", EntityType: "provider_account",
			EntityID: r.AccountID, After: map[string]any{"requestedAt": r.RequestedAt}})
	})
}

// PendingRebinds implements Store.
func (s *PGStore) PendingRebinds(ctx context.Context) ([]RebindRequest, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id, requested_at, requested_by FROM smpp_rebind_requests`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RebindRequest, error) {
		var r RebindRequest
		err := row.Scan(&r.AccountID, &r.RequestedAt, &r.RequestedBy)
		r.RequestedAt = r.RequestedAt.UTC()
		return r, err
	})
}

// DoneRebind implements Store.
func (s *PGStore) DoneRebind(ctx context.Context, r RebindRequest) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM smpp_rebind_requests WHERE account_id = $1 AND requested_at = $2`, r.AccountID, r.RequestedAt)
	return err
}

// Cleanup implements Store. Old mappings are deleted in chunks so a large
// backlog never holds one long transaction.
func (s *PGStore) Cleanup(ctx context.Context, before, moBefore time.Time) error {
	for {
		tag, err := s.pool.Exec(ctx,
			`DELETE FROM smpp_messages WHERE ctid IN (
			   SELECT ctid FROM smpp_messages WHERE submitted_at < $1 LIMIT 5000)`, before)
		if err != nil {
			return fmt.Errorf("smpp: cleanup messages: %w", err)
		}
		if tag.RowsAffected() < 5000 {
			break
		}
	}
	for _, q := range []string{
		`DELETE FROM smpp_mo_parts WHERE received_at < $1`,
		`DELETE FROM smpp_rebind_requests WHERE requested_at < $1`,
		`DELETE FROM smpp_bind_status WHERE updated_at < $1`,
	} {
		if _, err := s.pool.Exec(ctx, q, moBefore); err != nil {
			return fmt.Errorf("smpp: cleanup: %w", err)
		}
	}
	return nil
}
