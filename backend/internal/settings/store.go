package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
)

// CacheTTL is how long Store.Get serves a cached copy. Admin edits made
// through another Store instance (another process) take effect within it.
const CacheTTL = 5 * time.Second

// Store implements Reader over the app_settings table and saves admin
// edits. Safe for concurrent use.
type Store struct {
	clock clock.Clock

	mu     sync.Mutex
	cached Settings
	at     time.Time
	valid  bool
}

var _ Reader = (*Store)(nil)

// NewStore returns a Store.
func NewStore(clk clock.Clock) *Store { return &Store{clock: clk} }

func clone(s Settings) Settings {
	s.AlertMobiles = slices.Clone(s.AlertMobiles)
	return s
}

// Get returns the effective settings, cached for up to CacheTTL.
func (s *Store) Get(ctx context.Context, q db.Querier) (Settings, error) {
	now := s.clock.Now()
	s.mu.Lock()
	if s.valid && now.Sub(s.at) < CacheTTL && !now.Before(s.at) {
		out := clone(s.cached)
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	st, err := Load(ctx, q)
	if err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	s.cached, s.at, s.valid = clone(st), now, true
	s.mu.Unlock()
	return st, nil
}

// Invalidate drops the cached copy.
func (s *Store) Invalidate() {
	s.mu.Lock()
	s.valid = false
	s.mu.Unlock()
}

// Load reads the effective settings without caching: saved values, with
// Defaults for keys never saved.
func Load(ctx context.Context, q db.Querier) (Settings, error) {
	st := Defaults()
	rows, err := q.Query(ctx, `SELECT key, value FROM app_settings WHERE key = ANY($1)`,
		[]string{KeyAdvertisingWindow, KeyDefaultDailyMessageLimit, KeyDefaultMaxTPS, KeyBlockLinksOnAdvertising, KeyAlertMobiles,
			KeyRequireAdminTOTP})
	if err != nil {
		return Settings{}, fmt.Errorf("settings: load: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return Settings{}, fmt.Errorf("settings: load: %w", err)
		}
		var target any
		switch key {
		case KeyAdvertisingWindow:
			target = &st.AdvertisingWindow
		case KeyDefaultDailyMessageLimit:
			target = &st.DefaultDailyMessageLimit
		case KeyDefaultMaxTPS:
			target = &st.DefaultMaxTPS
		case KeyBlockLinksOnAdvertising:
			target = &st.BlockLinksOnAdvertising
		case KeyAlertMobiles:
			target = &st.AlertMobiles
		case KeyRequireAdminTOTP:
			target = &st.RequireAdminTOTP
		}
		if err := json.Unmarshal(raw, target); err != nil {
			return Settings{}, fmt.Errorf("settings: key %s: %w", key, err)
		}
	}
	if err := rows.Err(); err != nil {
		return Settings{}, fmt.Errorf("settings: load: %w", err)
	}
	if st.AlertMobiles == nil {
		st.AlertMobiles = []string{}
	}
	return st, nil
}

// Save validates st and stores every key in tx (full replacement),
// recording adminID ("" = system) and an audit entry. The cache of this
// Store is dropped.
func (s *Store) Save(ctx context.Context, tx pgx.Tx, st Settings, adminID string) error {
	if err := st.Validate(); err != nil {
		return err
	}
	before, err := Load(ctx, tx)
	if err != nil {
		return err
	}
	if st.AlertMobiles == nil {
		st.AlertMobiles = []string{}
	}
	now := s.clock.Now().UTC()
	var by any
	if adminID != "" {
		by = adminID
	}
	for key, v := range map[string]any{
		KeyAdvertisingWindow:        st.AdvertisingWindow,
		KeyDefaultDailyMessageLimit: st.DefaultDailyMessageLimit,
		KeyDefaultMaxTPS:            st.DefaultMaxTPS,
		KeyBlockLinksOnAdvertising:  st.BlockLinksOnAdvertising,
		KeyAlertMobiles:             st.AlertMobiles,
		KeyRequireAdminTOTP:         st.RequireAdminTOTP,
	} {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO app_settings (key, value, updated_by, updated_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
			key, raw, by, now); err != nil {
			return fmt.Errorf("settings: save %s: %w", key, err)
		}
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "settings.update", EntityType: "settings", Before: before, After: st}); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}
