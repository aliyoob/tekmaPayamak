package smpp

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"tekmapayamak/internal/providers"
)

// ErrSegmentNotFound is returned by Store.ApplyReceipt when no segment of
// the account has the receipt's SMSC message id.
var ErrSegmentNotFound = errors.New("smpp: segment not found")

// SubmittedMessage is one recipient's message the SMSC accepted at least
// in part, with every planned segment.
type SubmittedMessage struct {
	MessageID   string
	ProviderRef string // first acknowledged segment's SMSC id
	MSISDN      string
	// Reported is the status the core records from the submit result
	// (SUBMITTED for OutcomeAccepted, AMBIGUOUS for OutcomeAmbiguous). A
	// receipt is handed to the sink when the aggregate differs from it
	// and Reported.Supersedes(aggregate).
	Reported    providers.Status
	SubmittedAt time.Time
	Segments    []SegmentRecord // in segment order, Seq 1..n
}

// SegmentRecord is one segment's state at submit time.
type SegmentRecord struct {
	Seq    int
	SMSCID string // "" when the SMSC never acknowledged the segment
	// Status: SUBMITTED (accepted), UNDELIVERED (refused after earlier
	// segments went out: the message cannot arrive whole), AMBIGUOUS (no
	// response) — see providers.AggregateSegments.
	Status  providers.Status
	RawCode string
}

// ReceiptResult is what applying one segment receipt did to its message.
type ReceiptResult struct {
	MessageID   string
	ProviderRef string
	MSISDN      string
	Status      providers.Status // the message's aggregate after the receipt
	Final       bool
	RawCode     string           // raw code of the segment report deciding the aggregate
	Reported    providers.Status // last status handed to the sink (or the submit status)
	// Report is true when Status should be handed to the sink: it differs
	// from Reported and Reported.Supersedes(Status).
	Report bool
}

// MOPart is one part of a concatenated MO message.
type MOPart struct {
	Line       string
	Source     string // as received
	Ref        int
	Total      int
	Seq        int
	Coding     byte
	Data       []byte
	ReceivedAt time.Time
}

// moKey identifies a concatenated MO message.
type moKey struct {
	Line, Source string
	Ref, Total   int
}

func (p MOPart) key() moKey { return moKey{p.Line, p.Source, p.Ref, p.Total} }

// BindStatus is the persisted runtime state of one bind (api/admin/smpp.yaml
// SmppBind), written by the gateway and read by cmd/api.
type BindStatus struct {
	AccountID   string    `json:"accountId"`
	Index       int       `json:"index"`
	Role        string    `json:"role"`     // trx | tx | rx
	Instance    string    `json:"instance"` // gateway process (host:pid)
	State       string    `json:"state"`
	StateSince  time.Time `json:"stateSince"`
	LastError   string    `json:"lastError"`
	LastErrorAt time.Time `json:"lastErrorAt"`  // zero if none
	SMSCSystem  string    `json:"smscSystemId"` // system_id the SMSC returned in bind_resp
	WindowSize  int       `json:"windowSize"`
	InFlight    int       `json:"inFlight"`
	Submitted   int64     `json:"submitted"`
	Accepted    int64     `json:"accepted"`
	Refused     int64     `json:"refused"`
	Throttled   int64     `json:"throttled"`
	NoResponse  int64     `json:"noResponse"`
	Receipts    int64     `json:"receipts"`
	MO          int64     `json:"mo"`
	Binds       int64     `json:"binds"`
	BindErrors  int64     `json:"bindErrors"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// RebindRequest asks the gateway to drop and re-open an account's binds.
type RebindRequest struct {
	AccountID   string
	RequestedAt time.Time
	RequestedBy string
}

// Store persists what the adapter must not lose: the segment → message
// mapping with each segment's latest status (for DLR aggregation),
// concatenated MO parts, bind status and rebind requests. PGStore is the
// production implementation (tables *_smpp_*); MemStore serves unit tests.
type Store interface {
	// RecordSubmits stores accepted messages and their segments. An SMSC
	// id already mapped for the account (an SMSC that reuses ids) is moved
	// to the new segment. Replays of the same message overwrite it.
	RecordSubmits(ctx context.Context, accountID string, msgs []SubmittedMessage) error
	// ApplyReceipt records a receipt for the segment whose SMSC id is one
	// of smscIDs (alternative spellings of one id, see idCandidates) when
	// the segment's current status Supersedes st, and returns the
	// message's aggregate. ErrSegmentNotFound when no segment matches.
	ApplyReceipt(ctx context.Context, accountID string, smscIDs []string, st providers.Status, rawCode string, at time.Time) (ReceiptResult, error)
	// MarkReported records that the sink accepted status to for the
	// message, if its reported status is still from.
	MarkReported(ctx context.Context, accountID, messageID string, from, to providers.Status) error
	// ReportedStatus returns the message's last reported status
	// (ErrSegmentNotFound for an unknown message).
	ReportedStatus(ctx context.Context, accountID, messageID string) (providers.Status, error)
	// AddMOPart stores a part (a repeated part is ignored) and returns all
	// parts in Seq order once every part of its message is stored.
	AddMOPart(ctx context.Context, accountID string, p MOPart) (parts []MOPart, complete bool, err error)
	// DeleteMOParts removes the parts of the message p belongs to.
	DeleteMOParts(ctx context.Context, accountID string, p MOPart) error
	// SaveBindStatus upserts rows and deletes the other rows of the same
	// accounts written by the same instance (binds that no longer exist).
	SaveBindStatus(ctx context.Context, rows []BindStatus) error
	// ListBindStatus returns bind rows, of one account when accountID is
	// not empty, ordered by account, role, index.
	ListBindStatus(ctx context.Context, accountID string) ([]BindStatus, error)
	// RequestRebind records (or refreshes) a rebind request.
	RequestRebind(ctx context.Context, r RebindRequest) error
	// PendingRebinds lists open rebind requests.
	PendingRebinds(ctx context.Context) ([]RebindRequest, error)
	// DoneRebind deletes the request if it was not refreshed since.
	DoneRebind(ctx context.Context, r RebindRequest) error
	// Cleanup deletes message mappings submitted before before, and MO
	// parts, rebind requests and bind rows older than moBefore.
	Cleanup(ctx context.Context, before, moBefore time.Time) error
}

// MemStore is an in-memory Store for tests and tools. Safe for concurrent
// use.
type MemStore struct {
	mu      sync.Mutex
	msgs    map[string]*memMsg            // account|message → message
	bySMSC  map[string]string             // account|smscID → account|message
	mo      map[string]map[moKey][]MOPart // account → parts
	binds   map[string]BindStatus         // account|role|index → row
	rebinds map[string]RebindRequest      // account → request
}

type memMsg struct {
	m       SubmittedMessage
	segs    []SegmentRecord
	created time.Time
}

// NewMemStore returns an empty MemStore.
func NewMemStore() *MemStore {
	return &MemStore{
		msgs: map[string]*memMsg{}, bySMSC: map[string]string{},
		mo: map[string]map[moKey][]MOPart{}, binds: map[string]BindStatus{},
		rebinds: map[string]RebindRequest{},
	}
}

func mkey(a, b string) string { return a + "|" + b }

// RecordSubmits implements Store.
func (s *MemStore) RecordSubmits(_ context.Context, accountID string, msgs []SubmittedMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range msgs {
		k := mkey(accountID, m.MessageID)
		if old, ok := s.msgs[k]; ok {
			for _, sg := range old.segs {
				if sg.SMSCID != "" && s.bySMSC[mkey(accountID, sg.SMSCID)] == k {
					delete(s.bySMSC, mkey(accountID, sg.SMSCID))
				}
			}
		}
		mm := &memMsg{m: m, segs: slices.Clone(m.Segments), created: m.SubmittedAt}
		s.msgs[k] = mm
		for _, sg := range mm.segs {
			if sg.SMSCID == "" {
				continue
			}
			if prev, ok := s.bySMSC[mkey(accountID, sg.SMSCID)]; ok && prev != k {
				if pm := s.msgs[prev]; pm != nil {
					for i := range pm.segs {
						if pm.segs[i].SMSCID == sg.SMSCID {
							pm.segs[i].SMSCID = ""
						}
					}
				}
			}
			s.bySMSC[mkey(accountID, sg.SMSCID)] = k
		}
	}
	return nil
}

// ApplyReceipt implements Store.
func (s *MemStore) ApplyReceipt(_ context.Context, accountID string, smscIDs []string, st providers.Status, rawCode string, _ time.Time) (ReceiptResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mm *memMsg
	var id string
	for _, c := range smscIDs {
		if k, ok := s.bySMSC[mkey(accountID, c)]; ok {
			mm, id = s.msgs[k], c
			break
		}
	}
	if mm == nil {
		return ReceiptResult{}, ErrSegmentNotFound
	}
	for i := range mm.segs {
		if mm.segs[i].SMSCID == id && mm.segs[i].Status.Supersedes(st) {
			mm.segs[i].Status, mm.segs[i].RawCode = st, rawCode
		}
	}
	return aggregate(mm.m, mm.segs, rawCode), nil
}

// aggregate builds the ReceiptResult of a message from its segments.
func aggregate(m SubmittedMessage, segs []SegmentRecord, fallbackRaw string) ReceiptResult {
	statuses := make([]providers.Status, len(segs))
	for i, sg := range segs {
		statuses[i] = sg.Status
	}
	agg, final := providers.AggregateSegments(statuses)
	raw := fallbackRaw
	for _, sg := range segs {
		if sg.Status == agg && sg.RawCode != "" {
			raw = sg.RawCode
			break
		}
	}
	return ReceiptResult{
		MessageID: m.MessageID, ProviderRef: m.ProviderRef, MSISDN: m.MSISDN,
		Status: agg, Final: final, RawCode: raw, Reported: m.Reported,
		Report: agg != "" && agg != m.Reported && m.Reported.Supersedes(agg),
	}
}

// MarkReported implements Store.
func (s *MemStore) MarkReported(_ context.Context, accountID, messageID string, from, to providers.Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := mkey(accountID, messageID)
	if mm, ok := s.msgs[k]; ok && mm.m.Reported == from {
		mm.m.Reported = to
	}
	return nil
}

// ReportedStatus implements Store.
func (s *MemStore) ReportedStatus(_ context.Context, accountID, messageID string) (providers.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mm, ok := s.msgs[mkey(accountID, messageID)]
	if !ok {
		return "", ErrSegmentNotFound
	}
	return mm.m.Reported, nil
}

// AddMOPart implements Store.
func (s *MemStore) AddMOPart(_ context.Context, accountID string, p MOPart) ([]MOPart, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc := s.mo[accountID]
	if acc == nil {
		acc = map[moKey][]MOPart{}
		s.mo[accountID] = acc
	}
	k := p.key()
	parts := acc[k]
	if !slices.ContainsFunc(parts, func(q MOPart) bool { return q.Seq == p.Seq }) {
		p.Data = slices.Clone(p.Data)
		parts = append(parts, p)
		acc[k] = parts
	}
	if len(parts) < p.Total {
		return nil, false, nil
	}
	out := slices.Clone(parts)
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, true, nil
}

// DeleteMOParts implements Store.
func (s *MemStore) DeleteMOParts(_ context.Context, accountID string, p MOPart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.mo[accountID], p.key())
	return nil
}

// SaveBindStatus implements Store.
func (s *MemStore) SaveBindStatus(_ context.Context, rows []BindStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := map[string]bool{}
	accounts := map[string]string{} // account → instance
	for _, r := range rows {
		k := bindKey(r)
		keep[k] = true
		accounts[r.AccountID] = r.Instance
		s.binds[k] = r
	}
	for k, r := range s.binds {
		if inst, ok := accounts[r.AccountID]; ok && inst == r.Instance && !keep[k] {
			delete(s.binds, k)
		}
	}
	return nil
}

func bindKey(r BindStatus) string {
	return r.AccountID + "|" + r.Role + "|" + strconv.Itoa(r.Index)
}

// ListBindStatus implements Store.
func (s *MemStore) ListBindStatus(_ context.Context, accountID string) ([]BindStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []BindStatus
	for _, r := range s.binds {
		if accountID == "" || r.AccountID == accountID {
			out = append(out, r)
		}
	}
	sortBinds(out)
	return out, nil
}

func sortBinds(rows []BindStatus) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.AccountID != b.AccountID {
			return a.AccountID < b.AccountID
		}
		if a.Role != b.Role {
			return a.Role < b.Role
		}
		return a.Index < b.Index
	})
}

// RequestRebind implements Store.
func (s *MemStore) RequestRebind(_ context.Context, r RebindRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rebinds[r.AccountID] = r
	return nil
}

// PendingRebinds implements Store.
func (s *MemStore) PendingRebinds(context.Context) ([]RebindRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RebindRequest, 0, len(s.rebinds))
	for _, r := range s.rebinds {
		out = append(out, r)
	}
	return out, nil
}

// DoneRebind implements Store.
func (s *MemStore) DoneRebind(_ context.Context, r RebindRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.rebinds[r.AccountID]; ok && cur.RequestedAt.Equal(r.RequestedAt) {
		delete(s.rebinds, r.AccountID)
	}
	return nil
}

// Cleanup implements Store.
func (s *MemStore) Cleanup(_ context.Context, before, moBefore time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, mm := range s.msgs {
		if mm.created.Before(before) {
			delete(s.msgs, k)
		}
	}
	for k, mk := range s.bySMSC {
		if _, ok := s.msgs[mk]; !ok {
			delete(s.bySMSC, k)
		}
	}
	for _, acc := range s.mo {
		for k, parts := range acc {
			if len(parts) > 0 && parts[0].ReceivedAt.Before(moBefore) {
				delete(acc, k)
			}
		}
	}
	for k, r := range s.rebinds {
		if r.RequestedAt.Before(moBefore) {
			delete(s.rebinds, k)
		}
	}
	for k, r := range s.binds {
		if r.UpdatedAt.Before(moBefore) {
			delete(s.binds, k)
		}
	}
	return nil
}

// Segments returns the stored segments of a message (tests).
func (s *MemStore) Segments(accountID, messageID string) []SegmentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mm, ok := s.msgs[mkey(accountID, messageID)]; ok {
		return slices.Clone(mm.segs)
	}
	return nil
}

// Messages returns the number of stored messages (tests).
func (s *MemStore) Messages() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.msgs)
}
