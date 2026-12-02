package portalapi

// Developer operations (developers tag): Public API keys, webhook
// endpoints and their deliveries, and the API call log — all of the
// active account only.

import (
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
	"tekmapayamak/internal/webhooks"
)

func apiKeyView(k tenant.APIKey) portalgen.ApiKey {
	out := portalgen.ApiKey{Id: authUUID(k.ID), Name: k.Name, Prefix: k.Prefix, Live: k.Live, Scopes: []portalgen.ApiScope{},
		AllowedIps: []string{}, LastUsedAt: authNullTime(k.LastUsedAt), ExpiresAt: authNullTime(k.ExpiresAt),
		RevokedAt: authNullTime(k.RevokedAt), CreatedAt: k.CreatedAt}
	for _, sc := range k.Scopes {
		out.Scopes = append(out.Scopes, portalgen.ApiScope(sc))
	}
	for _, p := range k.AllowedIPs {
		out.AllowedIps = append(out.AllowedIps, p.String())
	}
	return out
}

func authFieldError(field, code, msg string) *httpx.Error {
	e := httpx.Unprocessable("validation_failed", "Validation failed")
	e.Fields = []httpx.FieldError{{Field: field, Code: code, Message: msg}}
	return e
}

// apiScopes converts and de-duplicates scopes.
func apiScopes(in []portalgen.ApiScope) []tenant.Scope {
	out := make([]tenant.Scope, 0, len(in))
	for _, sc := range in {
		if !slices.Contains(out, tenant.Scope(sc)) {
			out = append(out, tenant.Scope(sc))
		}
	}
	return out
}

// allowedIPs parses an IP allowlist (422 naming the first bad entry).
func allowedIPs(in []string) ([]netip.Prefix, error) {
	ps, idx, err := tenant.ParseAllowedIPs(in)
	if err != nil {
		return nil, authFieldError("allowedIps."+strconv.Itoa(idx), "invalid_ip", "an IP address or CIDR prefix")
	}
	return ps, nil
}

// ownAPIKey returns key id of the active account, or 404.
func (s *Server) ownAPIKey(ctx context.Context, id string) (tenant.APIKey, error) {
	keys, err := s.auth.tenants.ListAPIKeys(ctx, s.pool, tenantOf(ctx))
	if err != nil {
		return tenant.APIKey{}, authErr(ctx, err)
	}
	for _, k := range keys {
		if k.ID == id {
			return k, nil
		}
	}
	return tenant.APIKey{}, httpx.NotFound("API key")
}

// ListApiKeys: GET /api-keys — Public API keys
func (s *Server) ListApiKeys(ctx context.Context, _ portalgen.ListApiKeysRequestObject) (portalgen.ListApiKeysResponseObject, error) {
	keys, err := s.auth.tenants.ListAPIKeys(ctx, s.pool, tenantOf(ctx))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListApiKeys200JSONResponse{Items: []portalgen.ApiKey{}, NextCursor: authNoCursor()}
	for _, k := range keys {
		out.Items = append(out.Items, apiKeyView(k))
	}
	return out, nil
}

// CreateApiKey: POST /api-keys — Create a key; the secret is shown once.
// A live key needs KYC level 1 (409 kyc_required).
func (s *Server) CreateApiKey(ctx context.Context, req portalgen.CreateApiKeyRequestObject) (portalgen.CreateApiKeyResponseObject, error) {
	p := principalFrom(ctx)
	b := req.Body
	name := strings.TrimSpace(b.Name)
	if name == "" {
		return nil, authFieldError("name", "required", "must not be blank")
	}
	in := tenant.APIKeyInput{Name: name, Scopes: apiScopes(b.Scopes), Live: b.Live, CreatedBy: p.UserID}
	if b.AllowedIps != nil {
		ps, err := allowedIPs(*b.AllowedIps)
		if err != nil {
			return nil, err
		}
		in.AllowedIPs = ps
	}
	if b.ExpiresAt != nil {
		if !b.ExpiresAt.After(s.now()) {
			return nil, authFieldError("expiresAt", "past", "must be in the future")
		}
		in.ExpiresAt = b.ExpiresAt.UTC()
	}
	if b.Live {
		t, err := s.auth.tenants.Get(ctx, s.pool, p.TenantID)
		if err != nil {
			return nil, authErr(ctx, err)
		}
		if t.KYCLevel < 1 {
			e := httpx.Conflict(tenant.CodeKYCRequired, "A live key needs KYC level 1")
			e.Detail = "complete the basic identity verification first; sandbox keys work meanwhile"
			return nil, e
		}
	}
	k, secret, err := s.auth.tenants.CreateAPIKey(ctx, p.TenantID, in)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.CreateApiKey201JSONResponse{Key: apiKeyView(k), Secret: secret}, nil
}

// UpdateApiKey: PATCH /api-keys/{apiKeyId} — Rename a key or change its scopes and IP allowlist
func (s *Server) UpdateApiKey(ctx context.Context, req portalgen.UpdateApiKeyRequestObject) (portalgen.UpdateApiKeyResponseObject, error) {
	k, err := s.ownAPIKey(ctx, req.ApiKeyId.String())
	if err != nil {
		return nil, err
	}
	var patch tenant.APIKeyPatch
	b := req.Body
	if b.Name != nil {
		name := strings.TrimSpace(*b.Name)
		if name == "" {
			return nil, authFieldError("name", "required", "must not be blank")
		}
		patch.Name = &name
	}
	if b.Scopes != nil {
		patch.Scopes = apiScopes(*b.Scopes)
	}
	if b.AllowedIps != nil {
		ps, err := allowedIPs(*b.AllowedIps)
		if err != nil {
			return nil, err
		}
		patch.AllowedIPs = ps
	}
	out, err := s.auth.tenants.UpdateAPIKey(ctx, k.ID, patch)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.UpdateApiKey200JSONResponse(apiKeyView(out)), nil
}

// RevokeApiKey: DELETE /api-keys/{apiKeyId} — Revoke a key (409
// api_key_revoked when it already is).
func (s *Server) RevokeApiKey(ctx context.Context, req portalgen.RevokeApiKeyRequestObject) (portalgen.RevokeApiKeyResponseObject, error) {
	k, err := s.ownAPIKey(ctx, req.ApiKeyId.String())
	if err != nil {
		return nil, err
	}
	if !k.RevokedAt.IsZero() {
		return nil, authErr(ctx, tenant.ErrAPIKeyRevoked)
	}
	if err := s.auth.tenants.RevokeAPIKey(ctx, k.ID); err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.RevokeApiKey204Response{}, nil
}

// ListApiLogs: GET /api-logs — Public API calls made with the account's keys (last 30 days)
func (s *Server) ListApiLogs(ctx context.Context, req portalgen.ListApiLogsRequestObject) (portalgen.ListApiLogsResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	if s.auth.apiLogs == nil {
		return nil, authUnavailable("API call log")
	}
	var f tenant.APILogFilter
	if req.Params.ApiKeyId != nil {
		f.APIKeyID = req.Params.ApiKeyId.String()
	}
	f.ErrorsOnly = req.Params.ErrorsOnly != nil && *req.Params.ErrorsOnly
	if req.Params.From != nil {
		f.From = *req.Params.From
	}
	if req.Params.To != nil {
		f.To = *req.Params.To
	}
	calls, next, err := s.auth.apiLogs.ListAPICalls(ctx, tenantOf(ctx), f, pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListApiLogs200JSONResponse{Items: []portalgen.ApiLog{}, NextCursor: authCursor(next)}
	for _, c := range calls {
		out.Items = append(out.Items, portalgen.ApiLog{Id: authUUID(c.ID), ApiKeyId: authUUID(c.APIKeyID), KeyPrefix: c.KeyPrefix,
			Method: c.Method, Path: c.Path, Status: c.Status, ErrorCode: authNullStr(c.ErrorCode), DurationMs: c.DurationMs,
			Ip: c.IP, CreatedAt: c.At})
	}
	return out, nil
}

// ---------------------------------------------------------------- webhooks

func authUnavailable(what string) *httpx.Error {
	return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Title: what + " is not available in this process"}
}

func webhookView(ep webhooks.Endpoint) portalgen.Webhook {
	out := portalgen.Webhook{Id: authUUID(ep.ID), Url: ep.URL, Events: []portalgen.WebhookEvent{},
		Description: authNullStr(ep.Description), Enabled: ep.Enabled, CreatedAt: ep.CreatedAt}
	for _, e := range ep.Events {
		out.Events = append(out.Events, portalgen.WebhookEvent(e))
	}
	return out
}

func deliveryView(d webhooks.Delivery) portalgen.WebhookDelivery {
	status := portalgen.WebhookDeliveryStatusPending
	switch d.Status {
	case webhooks.StatusSucceeded:
		status = portalgen.WebhookDeliveryStatusDelivered
	case webhooks.StatusFailed:
		status = portalgen.WebhookDeliveryStatusFailed
	}
	out := portalgen.WebhookDelivery{Id: authUUID(d.ID), Event: portalgen.WebhookEvent(d.EventType), Status: status,
		Attempts: d.Attempts, Error: authNullStr(d.LastError), CreatedAt: d.CreatedAt}
	out.ResponseStatus.SetNull()
	if d.LastStatusCode != nil {
		out.ResponseStatus.Set(*d.LastStatusCode)
	}
	out.LastAttemptAt.SetNull()
	if d.DeliveredAt != nil {
		out.LastAttemptAt.Set(d.DeliveredAt.UTC())
	}
	return out
}

func webhookEvents(in []portalgen.WebhookEvent) []string {
	out := make([]string, len(in))
	for i, e := range in {
		out[i] = string(e)
	}
	return out
}

// ownEndpoint returns webhook endpoint id of the active account, or 404.
func (s *Server) ownEndpoint(ctx context.Context, id string) (webhooks.Endpoint, error) {
	if s.auth.hooks == nil {
		return webhooks.Endpoint{}, authUnavailable("Webhooks")
	}
	ep, err := s.auth.hooks.GetEndpoint(ctx, id)
	if err != nil {
		return webhooks.Endpoint{}, authErr(ctx, err)
	}
	if ep.TenantID != tenantOf(ctx) {
		return webhooks.Endpoint{}, httpx.NotFound("webhook")
	}
	return ep, nil
}

// ListWebhooks: GET /webhooks — Webhook endpoints
func (s *Server) ListWebhooks(ctx context.Context, _ portalgen.ListWebhooksRequestObject) (portalgen.ListWebhooksResponseObject, error) {
	if s.auth.hooks == nil {
		return nil, authUnavailable("Webhooks")
	}
	eps, _, err := s.auth.hooks.ListEndpoints(ctx, tenantOf(ctx), "", 200)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListWebhooks200JSONResponse{Items: []portalgen.Webhook{}, NextCursor: authNoCursor()}
	for _, ep := range eps {
		out.Items = append(out.Items, webhookView(ep))
	}
	return out, nil
}

// CreateWebhook: POST /webhooks — Add an endpoint; the signing secret is shown once
func (s *Server) CreateWebhook(ctx context.Context, req portalgen.CreateWebhookRequestObject) (portalgen.CreateWebhookResponseObject, error) {
	if s.auth.hooks == nil {
		return nil, authUnavailable("Webhooks")
	}
	ep, secret, err := s.auth.hooks.CreateEndpoint(ctx, webhooks.EndpointInput{TenantID: tenantOf(ctx), URL: strings.TrimSpace(req.Body.Url),
		Events: webhookEvents(req.Body.Events), Description: strings.TrimSpace(strOrEmpty(req.Body.Description)), Enabled: true})
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.CreateWebhook201JSONResponse{Webhook: webhookView(ep), Secret: secret}, nil
}

// UpdateWebhook: PATCH /webhooks/{webhookId} — Change an endpoint's URL, events or enabled state
func (s *Server) UpdateWebhook(ctx context.Context, req portalgen.UpdateWebhookRequestObject) (portalgen.UpdateWebhookResponseObject, error) {
	ep, err := s.ownEndpoint(ctx, req.WebhookId.String())
	if err != nil {
		return nil, err
	}
	b := req.Body
	var p webhooks.EndpointPatch
	if b.Url != nil {
		u := strings.TrimSpace(*b.Url)
		p.URL = &u
	}
	if b.Events != nil {
		ev := webhookEvents(*b.Events)
		p.Events = &ev
	}
	if b.Description.IsSpecified() {
		d := ""
		if !b.Description.IsNull() {
			d = strings.TrimSpace(b.Description.MustGet())
		}
		p.Description = &d
	}
	p.Enabled = b.Enabled
	out, err := s.auth.hooks.UpdateEndpoint(ctx, ep.ID, p)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.UpdateWebhook200JSONResponse(webhookView(out)), nil
}

// DeleteWebhook: DELETE /webhooks/{webhookId} — Delete an endpoint
func (s *Server) DeleteWebhook(ctx context.Context, req portalgen.DeleteWebhookRequestObject) (portalgen.DeleteWebhookResponseObject, error) {
	ep, err := s.ownEndpoint(ctx, req.WebhookId.String())
	if err != nil {
		return nil, err
	}
	if err := s.auth.hooks.DeleteEndpoint(ctx, ep.ID); err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.DeleteWebhook204Response{}, nil
}

// ListWebhookDeliveries: GET /webhooks/{webhookId}/deliveries — Delivery log of an endpoint
func (s *Server) ListWebhookDeliveries(ctx context.Context, req portalgen.ListWebhookDeliveriesRequestObject) (portalgen.ListWebhookDeliveriesResponseObject, error) {
	ep, err := s.ownEndpoint(ctx, req.WebhookId.String())
	if err != nil {
		return nil, err
	}
	cursor, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	ds, next, err := s.auth.hooks.ListDeliveries(ctx, webhooks.DeliveryFilter{EndpointID: ep.ID, TenantID: ep.TenantID}, cursor,
		pageLimit(req.Params.Limit))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListWebhookDeliveries200JSONResponse{Items: []portalgen.WebhookDelivery{}, NextCursor: authCursor(next)}
	for _, d := range ds {
		out.Items = append(out.Items, deliveryView(d))
	}
	return out, nil
}

// ReplayWebhookDelivery: POST /webhook-deliveries/{deliveryId}/replay — Send a delivery again
// (409 endpoint_disabled for a disabled endpoint).
func (s *Server) ReplayWebhookDelivery(ctx context.Context, req portalgen.ReplayWebhookDeliveryRequestObject) (portalgen.ReplayWebhookDeliveryResponseObject, error) {
	if s.auth.hooks == nil {
		return nil, authUnavailable("Webhooks")
	}
	d, err := s.auth.hooks.GetDelivery(ctx, req.DeliveryId.String())
	if err != nil {
		return nil, authErr(ctx, err)
	}
	if d.TenantID != tenantOf(ctx) {
		return nil, httpx.NotFound("webhook delivery")
	}
	out, err := s.auth.hooks.Replay(ctx, d.ID)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.ReplayWebhookDelivery202JSONResponse(deliveryView(out)), nil
}
