package routing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
)

// TrafficClass is the queueing/routing class of a message.
type TrafficClass string

const (
	ClassOTP           TrafficClass = "otp"
	ClassTransactional TrafficClass = "transactional"
	ClassBulk          TrafficClass = "bulk" // advertising lines
)

// Valid reports whether c is a defined class.
func (c TrafficClass) Valid() bool {
	return c == ClassOTP || c == ClassTransactional || c == ClassBulk
}

// ErrRuleNotFound is returned for an unknown rule id.
var ErrRuleNotFound = errors.New("routing: rule not found")

// ErrInvalidRule wraps rule validation failures.
var ErrInvalidRule = errors.New("routing: invalid rule")

// Rule reorders or restricts the provider accounts of a sender line for the
// messages it matches. Empty/nil conditions match anything.
type Rule struct {
	ID       string
	Name     string
	Priority int
	// Conditions.
	TenantID     string
	TrafficClass TrafficClass
	Operator     *msisdn.Operator
	LineNumber   string
	// AccountIDs is the preferred order. Accounts not on the sender line
	// are ignored (a rule can never add a route).
	AccountIDs []string
	// Exclusive restricts the candidates to AccountIDs; otherwise the
	// line's other accounts follow in line order (still usable for
	// failover).
	Exclusive bool
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Matches reports whether r applies to q.
func (r Rule) Matches(q Query) bool {
	if !r.Enabled {
		return false
	}
	if r.TenantID != "" && r.TenantID != q.TenantID {
		return false
	}
	if r.TrafficClass != "" && r.TrafficClass != q.Class {
		return false
	}
	if r.Operator != nil && *r.Operator != q.Operator {
		return false
	}
	if r.LineNumber != "" && r.LineNumber != q.Line.Number {
		return false
	}
	return true
}

// Apply returns the line's accounts reordered (and, when Exclusive,
// restricted) by r.
func (r Rule) Apply(lineAccounts []string) []string {
	out := make([]string, 0, len(lineAccounts))
	for _, id := range r.AccountIDs {
		if slices.Contains(lineAccounts, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if r.Exclusive {
		return out
	}
	for _, id := range lineAccounts {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// RuleInput creates a rule.
type RuleInput struct {
	Name         string
	Priority     int
	TenantID     string
	TrafficClass TrafficClass
	Operator     *msisdn.Operator
	LineNumber   string
	AccountIDs   []string
	Exclusive    bool
	Enabled      bool
}

// RulePatch updates a rule: nil = unchanged. For the condition fields a
// pointer to the zero value clears the condition (Operator: ClearOperator).
type RulePatch struct {
	Name          *string
	Priority      *int
	TenantID      *string
	TrafficClass  *TrafficClass
	Operator      *msisdn.Operator
	ClearOperator bool
	LineNumber    *string
	AccountIDs    *[]string
	Exclusive     *bool
	Enabled       *bool
}

func validateRule(r Rule) error {
	var errs []string
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 200 {
		errs = append(errs, "name must be 1..200 characters")
	}
	if r.Priority < 0 || r.Priority > 10000 {
		errs = append(errs, "priority must be 0..10000")
	}
	if r.TrafficClass != "" && !r.TrafficClass.Valid() {
		errs = append(errs, "unknown traffic class")
	}
	if len(r.AccountIDs) == 0 {
		errs = append(errs, "accountIds must not be empty")
	}
	for _, id := range r.AccountIDs {
		if _, err := ids.Parse(id); err != nil {
			errs = append(errs, "accountIds must be UUIDs")
			break
		}
	}
	if r.TenantID != "" {
		if _, err := ids.Parse(r.TenantID); err != nil {
			errs = append(errs, "tenantId must be a UUID")
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidRule, strings.Join(errs, "; "))
	}
	return nil
}

// RuleStore persists routing_rules.
type RuleStore struct{}

const ruleCols = `id, name, priority, tenant_id, traffic_class, operator, line_number, account_ids, exclusive, enabled, created_at, updated_at`

func scanRule(row pgx.Row) (Rule, error) {
	var (
		r        Rule
		tenantID *string
		class    *string
		op       *int16
		line     *string
	)
	if err := row.Scan(&r.ID, &r.Name, &r.Priority, &tenantID, &class, &op, &line, &r.AccountIDs,
		&r.Exclusive, &r.Enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return Rule{}, err
	}
	if tenantID != nil {
		r.TenantID = *tenantID
	}
	if class != nil {
		r.TrafficClass = TrafficClass(*class)
	}
	if op != nil {
		o := msisdn.Operator(*op)
		r.Operator = &o
	}
	if line != nil {
		r.LineNumber = *line
	}
	return r, nil
}

// List returns every rule in evaluation order (priority, then creation).
func (RuleStore) List(ctx context.Context, q db.Querier) ([]Rule, error) {
	rows, err := q.Query(ctx, `SELECT `+ruleCols+` FROM routing_rules ORDER BY priority, created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("routing: list rules: %w", err)
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, fmt.Errorf("routing: scan rule: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get returns one rule.
func (RuleStore) Get(ctx context.Context, q db.Querier, id string) (Rule, error) {
	if _, err := ids.Parse(id); err != nil {
		return Rule{}, ErrRuleNotFound
	}
	r, err := scanRule(q.QueryRow(ctx, `SELECT `+ruleCols+` FROM routing_rules WHERE id = $1`, id))
	if db.IsNotFound(err) {
		return Rule{}, ErrRuleNotFound
	}
	if err != nil {
		return Rule{}, fmt.Errorf("routing: get rule: %w", err)
	}
	return r, nil
}

// Create inserts a rule.
func (RuleStore) Create(ctx context.Context, q db.Querier, in RuleInput, now time.Time) (Rule, error) {
	r := Rule{ID: ids.NewString(), Name: in.Name, Priority: in.Priority, TenantID: in.TenantID,
		TrafficClass: in.TrafficClass, Operator: in.Operator, LineNumber: in.LineNumber,
		AccountIDs: in.AccountIDs, Exclusive: in.Exclusive, Enabled: in.Enabled, CreatedAt: now, UpdatedAt: now}
	if err := validateRule(r); err != nil {
		return Rule{}, err
	}
	if err := writeRule(ctx, q, r, true); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// Update applies p to rule id.
func (s RuleStore) Update(ctx context.Context, q db.Querier, id string, p RulePatch, now time.Time) (Rule, error) {
	r, err := s.Get(ctx, q, id)
	if err != nil {
		return Rule{}, err
	}
	if p.Name != nil {
		r.Name = *p.Name
	}
	if p.Priority != nil {
		r.Priority = *p.Priority
	}
	if p.TenantID != nil {
		r.TenantID = *p.TenantID
	}
	if p.TrafficClass != nil {
		r.TrafficClass = *p.TrafficClass
	}
	if p.ClearOperator {
		r.Operator = nil
	} else if p.Operator != nil {
		o := *p.Operator
		r.Operator = &o
	}
	if p.LineNumber != nil {
		r.LineNumber = *p.LineNumber
	}
	if p.AccountIDs != nil {
		r.AccountIDs = *p.AccountIDs
	}
	if p.Exclusive != nil {
		r.Exclusive = *p.Exclusive
	}
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	r.UpdatedAt = now
	if err := validateRule(r); err != nil {
		return Rule{}, err
	}
	if err := writeRule(ctx, q, r, false); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// Delete removes a rule.
func (RuleStore) Delete(ctx context.Context, q db.Querier, id string) error {
	if _, err := ids.Parse(id); err != nil {
		return ErrRuleNotFound
	}
	tag, err := q.Exec(ctx, `DELETE FROM routing_rules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("routing: delete rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRuleNotFound
	}
	return nil
}

func writeRule(ctx context.Context, q db.Querier, r Rule, insert bool) error {
	var op *int16
	if r.Operator != nil {
		v := int16(*r.Operator)
		op = &v
	}
	args := []any{r.ID, r.Name, r.Priority, nullStr(r.TenantID), nullStr(string(r.TrafficClass)), op,
		nullStr(r.LineNumber), r.AccountIDs, r.Exclusive, r.Enabled, r.CreatedAt, r.UpdatedAt}
	var err error
	if insert {
		_, err = q.Exec(ctx, `INSERT INTO routing_rules (`+ruleCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, args...)
	} else {
		_, err = q.Exec(ctx, `UPDATE routing_rules SET name=$2, priority=$3, tenant_id=$4, traffic_class=$5, operator=$6,
			line_number=$7, account_ids=$8, exclusive=$9, enabled=$10, updated_at=$11 WHERE id=$1`,
			append(args[:10:10], r.UpdatedAt)...)
	}
	if err != nil {
		return fmt.Errorf("routing: write rule: %w", err)
	}
	return nil
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
