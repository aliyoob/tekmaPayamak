package billingtest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
)

// MemLedger is an in-memory billing.Ledger that follows the contract and
// passes Run. Other modules may use it as their ledger fake (it ignores the
// pgx.Tx argument, so a rolled-back caller transaction does NOT undo its
// postings). Safe for concurrent use.
type MemLedger struct {
	mu      sync.Mutex
	seq     atomic.Int64
	wallets map[string]*billing.Balance
	holds   map[string]*memHold
	byRef   map[string]string // tenant|ref → hold id
	ops     map[string]memOp  // hold|kind|ref → op
	refunds map[string]billing.Charge
}

type memHold struct {
	tenant                     string
	amount, captured, released money.Rial
	open                       bool
	expiresAt                  time.Time
}

type memOp struct {
	amount money.Rial
	c      billing.Charge
}

var _ billing.Ledger = (*MemLedger)(nil)

// NewMemLedger returns an empty ledger.
func NewMemLedger() *MemLedger {
	return &MemLedger{wallets: map[string]*billing.Balance{}, holds: map[string]*memHold{}, byRef: map[string]string{},
		ops: map[string]memOp{}, refunds: map[string]billing.Charge{}}
}

// Fund credits a tenant's Available (test setup).
func (m *MemLedger) Fund(tenantID string, amount money.Rial) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.wallet(tenantID).Available += amount
}

// HoldExpiresAt returns a hold's ExpiresAt (zero for unknown holds).
func (m *MemLedger) HoldExpiresAt(holdID string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h := m.holds[holdID]; h != nil {
		return h.expiresAt
	}
	return time.Time{}
}

func (m *MemLedger) wallet(t string) *billing.Balance {
	w := m.wallets[t]
	if w == nil {
		w = &billing.Balance{}
		m.wallets[t] = w
	}
	return w
}

func okRef(ref string) bool { return ref != "" && len(ref) <= billing.MaxRefLen }

// Hold implements billing.Ledger.
func (m *MemLedger) Hold(_ context.Context, _ pgx.Tx, req billing.HoldRequest) (string, error) {
	if req.TenantID == "" || req.Amount <= 0 || !okRef(req.Ref) {
		return "", billing.ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.byRef[req.TenantID+"|"+req.Ref]; ok {
		if m.holds[id].amount != req.Amount {
			return "", billing.ErrRefConflict
		}
		return id, nil
	}
	w := m.wallet(req.TenantID)
	if w.Available < req.Amount {
		return "", billing.ErrInsufficientFunds
	}
	id := fmt.Sprintf("01900000-0000-7000-8000-%012d", m.seq.Add(1))
	m.holds[id] = &memHold{tenant: req.TenantID, amount: req.Amount, open: true, expiresAt: req.ExpiresAt}
	m.byRef[req.TenantID+"|"+req.Ref] = id
	w.Available -= req.Amount
	w.Held += req.Amount
	return id, nil
}

// op applies a hold operation under the contract's check order.
func (m *MemLedger) op(holdID, kind, ref string, amount money.Rial, c billing.Charge) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.holds[holdID]
	if h == nil {
		return billing.ErrHoldNotFound
	}
	key := holdID + "|" + kind + "|" + ref
	if prev, ok := m.ops[key]; ok {
		if kind != "release_remaining" && (prev.amount != amount || prev.c != c) {
			return billing.ErrRefConflict
		}
		return nil
	}
	if !h.open {
		if kind == "release_remaining" {
			return nil
		}
		return billing.ErrHoldClosed
	}
	rem := h.amount - h.captured - h.released
	if kind == "release_remaining" {
		amount = rem
	} else if amount > rem {
		return billing.ErrHoldExceeded
	}
	w := m.wallet(h.tenant)
	w.Held -= amount
	if kind == "capture" {
		h.captured += amount
	} else {
		h.released += amount
		w.Available += amount
	}
	if kind == "release_remaining" || h.captured+h.released == h.amount {
		h.open = false
	}
	m.ops[key] = memOp{amount: amount, c: c}
	return nil
}

// Capture implements billing.Ledger.
func (m *MemLedger) Capture(_ context.Context, _ pgx.Tx, holdID string, c billing.Charge, ref string) error {
	if holdID == "" || !okRef(ref) || c.Net < 0 || c.VAT < 0 || c.Levy < 0 || c.Gross() <= 0 {
		return billing.ErrInvalidRequest
	}
	return m.op(holdID, "capture", ref, c.Gross(), c)
}

// Release implements billing.Ledger.
func (m *MemLedger) Release(_ context.Context, _ pgx.Tx, holdID string, amount money.Rial, ref string) error {
	if holdID == "" || !okRef(ref) || amount <= 0 {
		return billing.ErrInvalidRequest
	}
	return m.op(holdID, "release", ref, amount, billing.Charge{})
}

// ReleaseRemaining implements billing.Ledger.
func (m *MemLedger) ReleaseRemaining(_ context.Context, _ pgx.Tx, holdID string, ref string) error {
	if holdID == "" || !okRef(ref) {
		return billing.ErrInvalidRequest
	}
	return m.op(holdID, "release_remaining", ref, 0, billing.Charge{})
}

// Refund implements billing.Ledger.
func (m *MemLedger) Refund(_ context.Context, _ pgx.Tx, tenantID string, c billing.Charge, ref string) error {
	if tenantID == "" || !okRef(ref) || c.Net < 0 || c.VAT < 0 || c.Levy < 0 || c.Gross() <= 0 {
		return billing.ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := tenantID + "|" + ref
	if prev, ok := m.refunds[key]; ok {
		if prev != c {
			return billing.ErrRefConflict
		}
		return nil
	}
	m.refunds[key] = c
	m.wallet(tenantID).Available += c.Gross()
	return nil
}

// Balance implements billing.Ledger.
func (m *MemLedger) Balance(_ context.Context, _ db.Querier, tenantID string) (billing.Balance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w := m.wallets[tenantID]; w != nil {
		return *w, nil
	}
	return billing.Balance{}, nil
}
