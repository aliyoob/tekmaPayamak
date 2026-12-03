package messaging

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Blocked reports which of msisdns (canonical) opted out of tenantID's
// messages (لغو۱۱ to one of its lines, or an admin entry) or are on the
// global blacklist. The phone book shows them as opted out.
func (s *Service) Blocked(ctx context.Context, q db.Querier, tenantID string, msisdns []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(msisdns) == 0 {
		return out, nil
	}
	if _, err := ids.Parse(tenantID); err != nil {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT msisdn FROM optouts WHERE tenant_id = $1 AND msisdn = ANY($2)
		UNION SELECT msisdn FROM blacklist WHERE msisdn = ANY($2)`, tenantID, msisdns)
	if err != nil {
		return nil, fmt.Errorf("messaging: blocked numbers: %w", err)
	}
	listed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, n := range listed {
		out[n] = true
	}
	return out, nil
}
