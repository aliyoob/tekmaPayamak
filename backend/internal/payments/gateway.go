// Package payments runs online wallet top-ups through a Shaparak payment
// gateway (docs/customer-panel-plan.md §8): payment intents with an
// Idempotency-Key, server-side verification, the wallet credit (billing
// ledger kind topup_online, ref payment:<id>) together with the invoice,
// reconciliation of open payments, and the customer side of bank-transfer
// top-ups (receipts and billing top-ups decided by admins). Owner: portal
// session (kyc agent).
//
// Gateways implement the Gateway contract (gateway.go); payments/fake is
// the simulator for dev and test (a DB-backed page served by the portal
// API under /portal/v1/_fake/gateway/{token}). Real adapters (zibal,
// vandar) come in sprint 6 and are never built in dev or test.
package payments

import (
	"context"
	"errors"
	"fmt"

	"tekmapayamak/internal/platform/money"
)

// Gateway is a payment gateway adapter.
type Gateway interface {
	// Name is the adapter name stored with each payment (Payment.gateway).
	Name() string
	// Create registers a payment and returns the gateway token and the
	// page to send the customer's browser to. It must not block longer
	// than the request (the caller's ctx bounds it).
	Create(ctx context.Context, req CreateRequest) (Created, error)
	// Verify settles a payment server-side. It is idempotent at the
	// gateway: verifying a verified payment again answers Paid with
	// AlreadyVerified. A payment the customer has not finished, or whose
	// settlement is delayed, answers Pending.
	Verify(ctx context.Context, req VerifyRequest) (Result, error)
	// Inquiry reads a payment's state without settling it.
	Inquiry(ctx context.Context, token string) (Result, error)
}

// Refunder is optional: return a verified payment to the payer's card.
type Refunder interface {
	Refund(ctx context.Context, token string, amount money.Rial) error
}

// CreateRequest starts a payment.
type CreateRequest struct {
	PaymentID   string
	Amount      money.Rial
	CallbackURL string // where the gateway returns the browser
	Description string
	Mobile      string // payer's mobile (canonical), for gateways that prefill it
}

// Created is a registered payment.
type Created struct {
	Token       string
	RedirectURL string
}

// VerifyRequest settles a payment.
type VerifyRequest struct {
	Token  string
	Amount money.Rial
}

// Status is a payment's state at the gateway.
type Status string

const (
	StatusPending  Status = "pending" // not paid yet, or settlement delayed
	StatusPaid     Status = "paid"
	StatusFailed   Status = "failed"
	StatusCanceled Status = "canceled"
)

// Result is the gateway's answer.
type Result struct {
	Status          Status
	Amount          money.Rial // paid amount (0 = not reported)
	RefNumber       string     // bank reference (شماره پیگیری)
	CardMasked      string     // e.g. 603799******1234
	FailureCode     string
	AlreadyVerified bool
}

// ErrorClass of a gateway error.
type ErrorClass string

const (
	// ClassTemporary: the gateway is unreachable or busy; try again later.
	ClassTemporary ErrorClass = "temporary"
	// ClassPermanent: the gateway refused the request for good (bad
	// merchant, amount mismatch, unknown token).
	ClassPermanent ErrorClass = "permanent"
)

// Error is the error type adapters return.
type Error struct {
	Class   ErrorClass
	Code    string
	Message string
	Err     error
}

func (e *Error) Error() string {
	s := fmt.Sprintf("payment gateway %s error %s", e.Class, e.Code)
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// AsError extracts *Error; anything else (network, context) is temporary.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Class: ClassTemporary, Code: "unclassified", Err: err}
}
