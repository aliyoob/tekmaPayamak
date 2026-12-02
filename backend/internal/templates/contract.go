// Package templates owns message templates (OTP patterns), their approval
// workflow and mapping to provider-side template ids (PishgamRayan otpId).
// Owner: core session.
package templates

import (
	"context"
	"errors"
	"fmt"

	"tekmapayamak/internal/platform/db"
)

var (
	// ErrNotFound: no such template for this tenant.
	ErrNotFound = errors.New("templates: not found")
	// ErrNotApproved: the template is pending or rejected.
	ErrNotApproved = errors.New("templates: not approved")
	// ErrNoProviderRef: the template is not registered on that provider
	// account, so it cannot be sent through it.
	ErrNoProviderRef = errors.New("templates: no provider template id for this account")
	// ErrParamCount: the number of parameters differs from ParamCount.
	ErrParamCount = errors.New("templates: parameter count mismatch")
)

// Kind of template.
type Kind string

const (
	KindOTP  Kind = "otp"
	KindText Kind = "text"
)

// Status of a template.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

// Template uses positional placeholders {0}, {1}, … like PishgamRayan.
type Template struct {
	ID         string
	TenantID   string
	Kind       Kind
	Body       string
	ParamCount int
	Status     Status
}

// CheckParams reports whether the template may be sent with params: it
// returns ErrNotApproved unless Status is StatusApproved, and an error
// wrapping ErrParamCount unless len(params) == ParamCount.
func (t Template) CheckParams(params []string) error {
	if t.Status != StatusApproved {
		return ErrNotApproved
	}
	if len(params) != t.ParamCount {
		return fmt.Errorf("%w: got %d, want %d", ErrParamCount, len(params), t.ParamCount)
	}
	return nil
}

// Directory is what the messaging core needs.
type Directory interface {
	// Get returns the template in any status, or ErrNotFound when it does
	// not exist or belongs to another tenant. Callers check CheckParams
	// before sending.
	Get(ctx context.Context, q db.Querier, tenantID, templateID string) (Template, error)
	// ProviderRef returns the provider-side template id for an account, or
	// ErrNoProviderRef when the template is not registered there (routing
	// then skips that account for template sends).
	ProviderRef(ctx context.Context, q db.Querier, templateID, providerAccountID string) (string, error)
}

// TenantLister is an optional extension of Directory: callers type-assert
// a Directory to it (the Public API's GET /v1/templates does, and answers
// 501 without it). templates.Service implements it.
type TenantLister interface {
	// ListForTenant returns tenantID's templates in every status, oldest
	// first; an empty slice when there are none (also for a tenantID that
	// is not a UUID). Callers check CheckParams before sending.
	ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]Template, error)
}
