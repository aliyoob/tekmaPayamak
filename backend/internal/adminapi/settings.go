package adminapi

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/settings"
)

func settingsView(st settings.Settings) coreapi.Settings {
	m := st.AlertMobiles
	if m == nil {
		m = []string{}
	}
	return coreapi.Settings{
		AdvertisingWindow:        coreapi.AdvertisingWindow{Start: st.AdvertisingWindow.Start, End: st.AdvertisingWindow.End},
		DefaultDailyMessageLimit: st.DefaultDailyMessageLimit,
		DefaultMaxTps:            st.DefaultMaxTPS,
		BlockLinksOnAdvertising:  st.BlockLinksOnAdvertising,
		AlertMobiles:             m,
		RequireAdminTotp:         st.RequireAdminTOTP,
	}
}

func (s *Server) GetSettings(ctx context.Context, _ coreapi.GetSettingsRequestObject) (coreapi.GetSettingsResponseObject, error) {
	st, err := settings.Load(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSettings200JSONResponse(settingsView(st)), nil
}

func (s *Server) UpdateSettings(ctx context.Context, req coreapi.UpdateSettingsRequestObject) (coreapi.UpdateSettingsResponseObject, error) {
	b := req.Body
	st := settings.Settings{
		AdvertisingWindow:        settings.Window{Start: b.AdvertisingWindow.Start, End: b.AdvertisingWindow.End},
		DefaultDailyMessageLimit: b.DefaultDailyMessageLimit,
		DefaultMaxTPS:            b.DefaultMaxTps,
		BlockLinksOnAdvertising:  b.BlockLinksOnAdvertising,
		AlertMobiles:             []string{},
		RequireAdminTOTP:         b.RequireAdminTotp,
	}
	seen := map[string]bool{}
	for i, m := range b.AlertMobiles {
		c, err := msisdn.Normalize(m)
		if err != nil {
			return nil, fieldErr("alertMobiles."+itoa(i), "invalid_value", "is not a valid Iranian mobile number")
		}
		if !seen[c] {
			seen[c] = true
			st.AlertMobiles = append(st.AlertMobiles, c)
		}
	}
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		return s.core.settings.Save(ctx, tx, st, ctxAdminID(ctx))
	})
	if errors.Is(err, settings.ErrInvalid) {
		return nil, validationFailed(httpx.FieldError{Code: "invalid_value", Message: "settings are invalid"})
	}
	if err != nil {
		return nil, err
	}
	s.core.settings.Invalidate()
	saved, err := settings.Load(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	return coreapi.UpdateSettings200JSONResponse(settingsView(saved)), nil
}
