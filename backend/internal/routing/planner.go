package routing

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/templates"
)

// Query describes the message(s) to route.
type Query struct {
	TenantID string
	Class    TrafficClass
	Operator msisdn.Operator
	Line     lines.Line
	// TemplateID is set for template sends. Accounts without a provider
	// ref for it are skipped unless AllowRendered (then they come after
	// the accounts that have one and send the rendered text).
	TemplateID    string
	AllowRendered bool
	// Kind is the submit shape, for capability breakers: SubmitTemplate for
	// template sends (each candidate without the template's ref is checked
	// as SubmitBroadcast, the rendered text it would be sent).
	Kind providers.SubmitKind
	// Exclude lists accounts already tried (failover).
	Exclude []string
}

// Candidate is one eligible account, in preference order.
type Candidate struct {
	AccountID string
	Kind      providers.Kind
	// TemplateRef is the provider template id ("" = send rendered text).
	TemplateRef string
	// Degraded is true when a breaker of the account (or of its line,
	// template or capability) is open: it is tried only after every
	// healthy candidate.
	Degraded bool
}

// Planner computes candidates from static data and circuit state only.
type Planner struct {
	Accounts  provideraccounts.Store
	Templates templates.Directory
	Rules     RuleStore
	Circuits  *Circuits
}

// Plan returns the candidate accounts for q: healthy ones first, each
// group in rule/line order. An empty result means no route.
func (p *Planner) Plan(ctx context.Context, q db.Querier, req Query) ([]Candidate, error) {
	order, err := p.order(ctx, q, req)
	if err != nil {
		return nil, err
	}
	var healthy, degraded, rendered []Candidate
	for _, id := range order {
		if slices.Contains(req.Exclude, id) {
			continue
		}
		rec, err := p.Accounts.Get(ctx, q, id)
		if errors.Is(err, provideraccounts.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("routing: load account: %w", err)
		}
		if rec.Status != provideraccounts.StatusActive || rec.Kind == providers.KindPishgamSmart {
			continue
		}
		c := Candidate{AccountID: id, Kind: rec.Kind}
		if req.TemplateID != "" {
			ref, err := p.Templates.ProviderRef(ctx, q, req.TemplateID, id)
			switch {
			case errors.Is(err, templates.ErrNoProviderRef):
				if !req.AllowRendered {
					continue
				}
			case err != nil:
				return nil, fmt.Errorf("routing: template ref: %w", err)
			default:
				c.TemplateRef = ref
			}
		}
		// routing_circuits is authoritative (it has the cooldown and half-open
		// state); the account's stored Circuit is only a mirror for the admin
		// panel and would keep an account degraded after its cooldown.
		if p.Circuits != nil {
			if c.Degraded, err = p.degraded(ctx, q, id, req, c.TemplateRef != ""); err != nil {
				return nil, err
			}
		} else {
			c.Degraded = rec.Circuit == provideraccounts.CircuitOpen
		}
		switch {
		case c.Degraded:
			degraded = append(degraded, c)
		case req.TemplateID != "" && c.TemplateRef == "":
			rendered = append(rendered, c)
		default:
			healthy = append(healthy, c)
		}
	}
	out := append(healthy, rendered...)
	return append(out, degraded...), nil
}

// order returns the line's accounts after the first matching rule.
func (p *Planner) order(ctx context.Context, q db.Querier, req Query) ([]string, error) {
	base := slices.Compact(slices.Clone(req.Line.ProviderAccountIDs))
	rules, err := p.Rules.List(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		if r.Matches(req) {
			return r.Apply(base), nil
		}
	}
	return base, nil
}

// candidateKind is the submit shape an account is actually sent: a
// template send (Query.Kind SubmitTemplate) goes as rendered text
// (SubmitBroadcast) through an account without the template's provider
// ref. Capability breakers are keyed by that shape (the submit worker
// trips them with the kind of the call it made), so an account that
// refused rendered OTPs is degraded for the next rendered OTP.
func candidateKind(k providers.SubmitKind, usesTemplate bool) providers.SubmitKind {
	if k == providers.SubmitTemplate && !usesTemplate {
		return providers.SubmitBroadcast
	}
	return k
}

func (p *Planner) degraded(ctx context.Context, q db.Querier, account string, req Query, usesTemplate bool) (bool, error) {
	keys := []Key{AccountKey(account), {AccountID: account, Scope: providers.ScopeSenderLine, Subject: req.Line.Number}}
	if usesTemplate {
		keys = append(keys, Key{AccountID: account, Scope: providers.ScopeTemplate, Subject: req.TemplateID})
	}
	if kind := candidateKind(req.Kind, usesTemplate); kind != 0 {
		keys = append(keys, Key{AccountID: account, Scope: providers.ScopeCapability, Subject: kind.String()})
	}
	for _, k := range keys {
		open, err := p.Circuits.IsOpen(ctx, q, k)
		if err != nil || open {
			return open, err
		}
	}
	return false, nil
}
