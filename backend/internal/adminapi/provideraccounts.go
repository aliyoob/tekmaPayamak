package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

func accountError(err error) error {
	var ce *provideraccounts.ConfigError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ce):
		e := httpx.Unprocessable("invalid_config", "The provider configuration is invalid")
		e.Detail = ce.Message
		e.Fields = []httpx.FieldError{{Field: "config", Code: "invalid_config", Message: "rejected by the provider adapter"}}
		return e
	case errors.Is(err, provideraccounts.ErrNotFound):
		return httpx.NotFound("provider account")
	case errors.Is(err, provideraccounts.ErrExists):
		return httpx.Conflict("provider_account_exists", "A provider account with this name exists")
	case errors.Is(err, provideraccounts.ErrUnknownKind):
		return httpx.Unprocessable("unknown_kind", "This provider kind is not available in this build")
	case errors.Is(err, provideraccounts.ErrBaseURLNotAllowed):
		e := httpx.Unprocessable("base_url_not_allowed", "baseUrl is not on the server allowlist")
		e.Fields = []httpx.FieldError{{Field: "config.baseUrl", Code: "base_url_not_allowed", Message: "is not allowed"}}
		return e
	case errors.Is(err, provideraccounts.ErrKindMismatch):
		return httpx.Unprocessable("kind_mismatch", "config.kind must stay the account's kind")
	case errors.Is(err, provideraccounts.ErrSecretRequired):
		return httpx.Unprocessable("secret_required_on_endpoint_change", "Send the secret together with an endpoint change")
	case errors.Is(err, provideraccounts.ErrSecretMissing):
		return httpx.Conflict("secret_missing", "No secret is stored for this account")
	case errors.Is(err, provideraccounts.ErrGatewayOnly):
		return httpx.Conflict("gateway_only", "This provider kind runs only in the smpp-gateway process")
	case errors.Is(err, provideraccounts.ErrInvalidInput):
		return validationFailed(httpx.FieldError{Code: "invalid_value", Message: "invalid input"})
	}
	return err
}

func accountView(v provideraccounts.View) coreapi.ProviderAccount {
	out := coreapi.ProviderAccount{
		Id: mustUUID(v.ID), Kind: coreapi.ProviderKind(v.Kind), Name: v.Name, Status: coreapi.ProviderAccountStatus(v.Status),
		HasSecret: v.HasSecret, CreatedAt: v.CreatedAt, ConfigUpdatedAt: v.ConfigUpdatedAt, UpdatedAt: v.UpdatedAt,
		MaxQps: nullInt(v.MaxQPS, v.MaxQPS > 0), MaxConcurrency: nullInt(v.MaxConcurrency, v.MaxConcurrency > 0),
		CircuitChangedAt: nullTime(v.CircuitChangedAt),
		LastBalance:      nullInt64(int64(v.LastBalance), !v.LastBalanceAt.IsZero()),
		LastBalanceAt:    nullTime(v.LastBalanceAt),
	}
	circuit := coreapi.CircuitState(v.Circuit)
	if circuit == "" {
		circuit = coreapi.CircuitStateClosed
	}
	out.Circuit = &circuit
	_ = out.Config.UnmarshalJSON(v.Config)
	out.LastCheck = nullable.NewNullNullable[coreapi.ProviderLastCheck]()
	if !v.LastCheck.At.IsZero() {
		lc := coreapi.ProviderLastCheck{CheckedAt: v.LastCheck.At, Ok: v.LastCheck.OK,
			Error: nullString(v.LastCheck.Error), EgressIp: nullString(v.LastCheck.EgressIP)}
		out.LastCheck.Set(lc)
	}
	return out
}

func (s *Server) ListProviderAccounts(ctx context.Context, req coreapi.ListProviderAccountsRequestObject) (coreapi.ListProviderAccountsResponseObject, error) {
	var kind providers.Kind
	var status provideraccounts.Status
	if req.Params.Kind != nil {
		kind = providers.Kind(*req.Params.Kind)
	}
	if req.Params.Status != nil {
		status = provideraccounts.Status(*req.Params.Status)
	}
	vs, err := s.core.accounts.List(ctx, s.pool, kind, status)
	if err != nil {
		return nil, err
	}
	out := coreapi.ListProviderAccounts200JSONResponse{Items: make([]coreapi.ProviderAccount, len(vs)), NextCursor: nullCursor("")}
	for i, v := range vs {
		out.Items[i] = accountView(v)
	}
	return out, nil
}

func (s *Server) CreateProviderAccount(ctx context.Context, req coreapi.CreateProviderAccountRequestObject) (coreapi.CreateProviderAccountResponseObject, error) {
	b := req.Body
	raw, err := b.Config.MarshalJSON()
	if err != nil {
		return nil, fieldErr("config", "invalid_value", "is invalid")
	}
	v, err := s.core.accounts.Create(ctx, provideraccounts.CreateInput{
		Name: b.Name, Config: raw, Secret: strOrEmpty(b.Secret), MaxQPS: b.MaxQps, MaxConcurrency: b.MaxConcurrency,
	})
	if err != nil {
		return nil, accountError(err)
	}
	return coreapi.CreateProviderAccount201JSONResponse(accountView(v)), nil
}

func (s *Server) ListProviderKinds(ctx context.Context, _ coreapi.ListProviderKindsRequestObject) (coreapi.ListProviderKindsResponseObject, error) {
	kinds := s.core.registry.Kinds()
	out := coreapi.ListProviderKinds200JSONResponse{Items: make([]coreapi.ProviderKindInfo, len(kinds)), NextCursor: nullCursor("")}
	for i, k := range kinds {
		pl := coreapi.ProviderPlacementAnyProcess
		if s.core.registry.Placement(k) == providers.PlacementGateway {
			pl = coreapi.ProviderPlacementGateway
		}
		out.Items[i] = coreapi.ProviderKindInfo{Kind: coreapi.ProviderKind(k), Placement: pl}
	}
	return out, nil
}

func (s *Server) GetProviderAccount(ctx context.Context, req coreapi.GetProviderAccountRequestObject) (coreapi.GetProviderAccountResponseObject, error) {
	v, err := s.core.accounts.GetView(ctx, s.pool, req.ProviderAccountId.String())
	if err != nil {
		return nil, accountError(err)
	}
	return coreapi.GetProviderAccount200JSONResponse(accountView(v)), nil
}

func (s *Server) UpdateProviderAccount(ctx context.Context, req coreapi.UpdateProviderAccountRequestObject) (coreapi.UpdateProviderAccountResponseObject, error) {
	b := req.Body
	p := provideraccounts.Patch{Name: b.Name, Secret: b.Secret}
	if b.Status != nil {
		st := provideraccounts.Status(*b.Status)
		p.Status = &st
	}
	if b.Config != nil {
		raw, err := b.Config.MarshalJSON()
		if err != nil {
			return nil, fieldErr("config", "invalid_value", "is invalid")
		}
		p.Config = json.RawMessage(raw)
	}
	if q := optional(b.MaxQps); q.Set {
		if q.Null {
			p.ClearMaxQPS = true
		} else {
			p.MaxQPS = &q.Value
		}
	}
	if c := optional(b.MaxConcurrency); c.Set {
		if c.Null {
			p.ClearMaxConcurrency = true
		} else {
			p.MaxConcurrency = &c.Value
		}
	}
	v, err := s.core.accounts.Update(ctx, req.ProviderAccountId.String(), p)
	if err != nil {
		return nil, accountError(err)
	}
	if v.Status == provideraccounts.StatusDisabled {
		s.core.manager.Invalidate(v.ID)
	}
	return coreapi.UpdateProviderAccount200JSONResponse(accountView(v)), nil
}

func (s *Server) SetProviderAccountSecret(ctx context.Context, req coreapi.SetProviderAccountSecretRequestObject) (coreapi.SetProviderAccountSecretResponseObject, error) {
	if err := s.core.accounts.SetSecret(ctx, req.ProviderAccountId.String(), req.Body.Secret); err != nil {
		return nil, accountError(err)
	}
	return coreapi.SetProviderAccountSecret204Response{}, nil
}

func (s *Server) CheckProviderAccount(ctx context.Context, req coreapi.CheckProviderAccountRequestObject) (coreapi.CheckProviderAccountResponseObject, error) {
	rep, err := s.core.accounts.Check(ctx, s.core.manager, s.log, req.ProviderAccountId.String())
	if err != nil {
		return nil, accountError(err)
	}
	out := coreapi.CheckProviderAccount200JSONResponse{
		Ok: rep.OK, CheckedAt: rep.CheckedAt, LatencyMs: int(rep.Latency.Milliseconds()),
		ErrorCode: nullString(rep.ErrorCode), Error: nullString(rep.Error), EgressIp: nullString(rep.EgressIP),
		Balance: nullable.NewNullNullable[int64](),
	}
	if rep.Balance != nil {
		out.Balance.Set(int64(*rep.Balance))
	}
	ls := make([]coreapi.ProviderLine, len(rep.Lines))
	for i, l := range rep.Lines {
		ls[i] = coreapi.ProviderLine{Number: l.Number, Type: coreapi.LineType(lineTypeOf(l.Type))}
	}
	out.Lines = &ls
	return out, nil
}

func (s *Server) TestSendProviderAccount(ctx context.Context, req coreapi.TestSendProviderAccountRequestObject) (coreapi.TestSendProviderAccountResponseObject, error) {
	if ok, wait := s.core.testSends.allow(ctxAdminID(ctx)); !ok {
		return nil, tooManyAttempts(ctx, "rate_limited", wait)
	}
	b := req.Body
	notAllowed := httpx.Unprocessable("recipient_not_allowed", "Test sends may only go to settings.alertMobiles")
	to, err := msisdn.Normalize(b.Recipient)
	if err != nil {
		return nil, notAllowed
	}
	st, err := s.core.settings.Get(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(st.AlertMobiles, to) {
		return nil, notAllowed
	}
	rec, a, err := s.core.accounts.Adapter(ctx, s.core.manager, req.ProviderAccountId.String())
	if err != nil {
		if errors.Is(err, provideraccounts.ErrNotFound) || errors.Is(err, provideraccounts.ErrGatewayOnly) || errors.Is(err, provideraccounts.ErrSecretMissing) {
			return nil, accountError(err)
		}
		return nil, providerError(err)
	}
	sms, ok := providers.AsSMS(a)
	if !ok {
		return nil, httpx.Unprocessable("not_supported", "This provider kind cannot send SMS")
	}
	sender := strOrEmpty(b.Sender)
	if sender == "" {
		l, err := s.core.lines.FirstActiveForAccount(ctx, s.pool, rec.ID)
		if errors.Is(err, lines.ErrNotFound) {
			return nil, fieldErr("sender", "required", "no active line is linked to this account; give a sender")
		}
		if err != nil {
			return nil, err
		}
		sender = l.Number
	}
	info := smsparts.Count(b.Body)
	sreq := providers.SubmitRequest{
		Kind: providers.SubmitBroadcast, Sender: sender, Body: b.Body, Encoding: info.Encoding, Parts: info.Parts,
		Recipients:     []providers.Recipient{{MessageID: ids.NewString(), MSISDN: to, Operator: msisdn.OperatorOf(to)}},
		IdempotencyKey: ids.NewString(),
	}
	start := s.clock.Now()
	out := coreapi.TestSendProviderAccount200JSONResponse{SentAt: start.UTC(), Sender: &sender}
	setErr := func(pe *providers.Error) {
		cls := coreapi.ProviderErrorClass(pe.Class)
		scope := coreapi.ProviderErrorScope(pe.EffectiveScope())
		out.ErrorClass, out.ErrorScope = &cls, &scope
		out.ErrorCode, out.Error = nullString(pe.Code), nullString(pe.Message)
	}
	setStatus := func(st providers.Status) {
		if st != "" {
			ms := coreapi.MessageStatus(st)
			out.Status = &ms
		}
	}
	if verr := sreq.Validate(sms.Capabilities()); verr != nil {
		pe := providers.AsError(verr)
		setErr(pe)
		setStatus(pe.FinalStatus())
	} else {
		cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		res, err := sms.Submit(cctx, sreq)
		cancel()
		out.BatchRef, out.RawCode = nullString(res.BatchRef), nullString(res.RawCode)
		switch {
		case err != nil:
			pe := providers.AsError(err)
			setErr(pe)
			switch pe.Class {
			case providers.ClassAmbiguous:
				setStatus(providers.StatusAmbiguous)
			case providers.ClassPermanent, providers.ClassAccountBlocked:
				setStatus(pe.FinalStatus())
			case providers.ClassOutsideWindow:
				setStatus(providers.StatusDeferred)
			}
		case len(res.Results) == 1:
			rr := res.Results[0]
			out.ProviderRef = nullString(rr.ProviderRef)
			out.Accepted = rr.Outcome == providers.OutcomeAccepted || rr.Outcome == providers.OutcomePendingDLR
			setStatus(rr.Status)
			if rr.Err != nil {
				setErr(rr.Err)
			}
		}
	}
	out.LatencyMs = int(s.clock.Now().Sub(start).Milliseconds())
	if err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "provider_account.test_send", EntityType: "provider_account",
			EntityID: rec.ID, After: map[string]any{"recipient": logx.MaskMSISDN(to), "sender": sender, "accepted": out.Accepted}})
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) ListProviderBalanceSnapshots(ctx context.Context, req coreapi.ListProviderBalanceSnapshotsRequestObject) (coreapi.ListProviderBalanceSnapshotsResponseObject, error) {
	p := req.Params
	after, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.accounts.ListBalanceSnapshots(ctx, s.pool, req.ProviderAccountId.String(),
		timeOrZero(p.From), timeOrZero(p.To), pageLimit(p.Limit), after)
	if errors.Is(err, provideraccounts.ErrInvalidInput) {
		return nil, badCursor()
	}
	if err != nil {
		return nil, accountError(err)
	}
	out := coreapi.ListProviderBalanceSnapshots200JSONResponse{Items: make([]coreapi.ProviderBalanceSnapshot, len(items)), NextCursor: nullCursor(next)}
	for i, sn := range items {
		out.Items[i] = coreapi.ProviderBalanceSnapshot{Balance: int64(sn.Balance), TakenAt: sn.TakenAt}
	}
	return out, nil
}
