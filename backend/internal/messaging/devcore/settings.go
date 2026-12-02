package devcore

import (
	"context"
	"encoding/json"
	"fmt"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/settings"
)

// Settings implements settings.Reader on the foundation table
// app_settings, with the key names and JSON shapes of the settings.Key*
// constants and settings.Defaults() for keys never saved. It does not
// cache.
type Settings struct{}

var _ settings.Reader = Settings{}

var settingKeys = []string{
	settings.KeyAdvertisingWindow, settings.KeyDefaultDailyMessageLimit, settings.KeyDefaultMaxTPS,
	settings.KeyBlockLinksOnAdvertising, settings.KeyAlertMobiles,
}

// Get implements settings.Reader.
func (Settings) Get(ctx context.Context, q db.Querier) (settings.Settings, error) {
	s := settings.Defaults()
	rows, err := q.Query(ctx, `SELECT key, value::text FROM app_settings WHERE key = ANY ($1)`, settingKeys)
	if err != nil {
		return settings.Settings{}, fmt.Errorf("devcore: settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return settings.Settings{}, fmt.Errorf("devcore: settings: %w", err)
		}
		var dst any
		switch key {
		case settings.KeyAdvertisingWindow:
			dst = &s.AdvertisingWindow
		case settings.KeyDefaultDailyMessageLimit:
			dst = &s.DefaultDailyMessageLimit
		case settings.KeyDefaultMaxTPS:
			dst = &s.DefaultMaxTPS
		case settings.KeyBlockLinksOnAdvertising:
			dst = &s.BlockLinksOnAdvertising
		case settings.KeyAlertMobiles:
			dst = &s.AlertMobiles
		default:
			continue
		}
		if err := json.Unmarshal([]byte(value), dst); err != nil {
			return settings.Settings{}, fmt.Errorf("devcore: settings %s: %w", key, err)
		}
	}
	if err := rows.Err(); err != nil {
		return settings.Settings{}, fmt.Errorf("devcore: settings: %w", err)
	}
	return s, nil
}

// Put validates s and saves every key to app_settings (tests and dev
// seeds; core owns the real admin endpoint).
func (Settings) Put(ctx context.Context, q db.Querier, s settings.Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	mobiles := s.AlertMobiles
	if mobiles == nil {
		mobiles = []string{}
	}
	for key, v := range map[string]any{
		settings.KeyAdvertisingWindow:        s.AdvertisingWindow,
		settings.KeyDefaultDailyMessageLimit: s.DefaultDailyMessageLimit,
		settings.KeyDefaultMaxTPS:            s.DefaultMaxTPS,
		settings.KeyBlockLinksOnAdvertising:  s.BlockLinksOnAdvertising,
		settings.KeyAlertMobiles:             mobiles,
	} {
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("devcore: settings %s: %w", key, err)
		}
		if _, err := q.Exec(ctx, `
			INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, string(b)); err != nil {
			return fmt.Errorf("devcore: put setting %s: %w", key, err)
		}
	}
	return nil
}
