package adminapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/money"
)

func billingError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, billing.ErrTopupNotFound):
		return httpx.NotFound("top-up")
	case errors.Is(err, billing.ErrAdjustmentNotFound):
		return httpx.NotFound("adjustment")
	case errors.Is(err, billing.ErrAlreadyDecided):
		return httpx.Conflict("already_decided", "The request was already decided")
	case errors.Is(err, billing.ErrDuplicateReference):
		return httpx.Conflict("duplicate_reference", "This reference is already used by another top-up")
	case errors.Is(err, billing.ErrReferenceRequired):
		e := httpx.Unprocessable("reference_required", "A bank reference is required for this method")
		e.Fields = []httpx.FieldError{{Field: "reference", Code: "required", Message: "is required for bank_transfer and pos"}}
		return e
	case errors.Is(err, billing.ErrNoteRequired):
		e := httpx.Unprocessable("note_required", "A note of at least 3 characters is required to reject")
		e.Fields = []httpx.FieldError{{Field: "note", Code: "required", Message: "is required when rejecting"}}
		return e
	case errors.Is(err, billing.ErrIdempotencyReused):
		return httpx.Unprocessable("idempotency_key_reused", "This Idempotency-Key was used with a different request")
	case errors.Is(err, billing.ErrInsufficientFunds):
		return httpx.Unprocessable("insufficient_funds", "The wallet's available balance is too low")
	case errors.Is(err, billing.ErrFileNotFound):
		return fieldErr("receiptFileId", "not_found", "receipt file does not exist")
	case errors.Is(err, billing.ErrReceiptInUse):
		return fieldErr("receiptFileId", "invalid_value", "receipt is already attached to another top-up")
	case errors.Is(err, billing.ErrPriceListNotFound):
		return httpx.NotFound("price list")
	case errors.Is(err, billing.ErrPriceListExists):
		return httpx.Conflict("price_list_exists", "A price list with this name exists")
	case errors.Is(err, billing.ErrDefaultRequired):
		return httpx.Conflict("default_required", "Make another price list the default instead")
	case errors.Is(err, billing.ErrEffectiveFromInPast):
		e := httpx.Unprocessable("effective_from_in_past", "effectiveFrom may not be in the past")
		e.Fields = []httpx.FieldError{{Field: "effectiveFrom", Code: "effective_from_in_past", Message: "may not be in the past"}}
		return e
	case errors.Is(err, billing.ErrDuplicatePriceItem):
		return httpx.Unprocessable("duplicate_price_item", "Each (channel, operator, encoding, lineClass) may appear once")
	case errors.Is(err, billing.ErrInvalidPriceItem), errors.Is(err, billing.ErrInvalidRequest):
		return validationFailed(httpx.FieldError{Code: "invalid_value", Message: "invalid input"})
	}
	return err
}

// fourEyes implements billing.FourEyes: the decider must be independent of
// the requester — neither the same admin nor linked to it through issued
// credentials in either direction or through a common issuer
// (iam.Service.CredentialLinkBetween).
func (s *Server) fourEyes(ctx context.Context, q db.Querier, requester, decider string) error {
	link, err := s.iam.CredentialLinkBetween(ctx, q, requester, decider)
	if err != nil {
		return err
	}
	return fourEyesViolation(link)
}

// fourEyesViolation is the 409 four_eyes_violation for link (nil when the
// admins are independent).
func fourEyesViolation(link iam.CredentialLink) error {
	if link == "" {
		return nil
	}
	violation := httpx.Conflict("four_eyes_violation", "A different, independent admin must decide this request")
	switch link {
	case iam.LinkRequesterIssued:
		violation.Detail = "the requester created your account or reset your password (directly or through an admin they issued)"
	case iam.LinkDeciderIssued:
		violation.Detail = "you created the requester's account or reset their password (directly or through an admin you issued)"
	case iam.LinkSharedIssuer:
		violation.Detail = "the same admin created or reset both your account and the requester's; ask an admin provisioned independently (cmd/api create-admin)"
	default:
		violation.Detail = "you requested this yourself"
	}
	return violation
}

func (s *Server) tenantMustExist(ctx context.Context, id string) error {
	ok, err := s.core.tenants.Exists(ctx, s.pool, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("tenant")
	}
	return nil
}

func requestHash(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *Server) GetWallet(ctx context.Context, req coreapi.GetWalletRequestObject) (coreapi.GetWalletResponseObject, error) {
	if err := s.tenantMustExist(ctx, req.TenantId.String()); err != nil {
		return nil, err
	}
	b, err := s.core.ledger.Balance(ctx, s.pool, req.TenantId.String())
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.GetWallet200JSONResponse{TenantId: req.TenantId, Available: int64(b.Available), Held: int64(b.Held), Currency: coreapi.WalletCurrencyIRR}, nil
}

func (s *Server) ListLedgerEntries(ctx context.Context, req coreapi.ListLedgerEntriesRequestObject) (coreapi.ListLedgerEntriesResponseObject, error) {
	p := req.Params
	if err := s.tenantMustExist(ctx, req.TenantId.String()); err != nil {
		return nil, err
	}
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.wallet.ListEntries(ctx, s.pool, req.TenantId.String(), timeOrZero(p.From), timeOrZero(p.To), pageLimit(p.Limit), after)
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListLedgerEntries200JSONResponse{Items: make([]coreapi.LedgerEntry, len(items)), NextCursor: nullCursor(next)}
	for i, e := range items {
		out.Items[i] = coreapi.LedgerEntry{
			Id: mustUUID(e.ID), TransactionId: mustUUID(e.TransactionID), Account: coreapi.LedgerEntryAccount(e.Account),
			Amount: int64(e.Amount), Kind: coreapi.LedgerEntryKind(e.Kind), Ref: nullString(e.Ref), Memo: nullString(e.Memo),
			CreatedAt: e.CreatedAt,
		}
	}
	return out, nil
}

func (s *Server) ListHolds(ctx context.Context, req coreapi.ListHoldsRequestObject) (coreapi.ListHoldsResponseObject, error) {
	p := req.Params
	if err := s.tenantMustExist(ctx, req.TenantId.String()); err != nil {
		return nil, err
	}
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	status := ""
	if p.Status != nil {
		status = string(*p.Status)
	}
	items, next, err := s.core.wallet.ListHolds(ctx, s.pool, req.TenantId.String(), status, pageLimit(p.Limit), after)
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListHolds200JSONResponse{Items: make([]coreapi.Hold, len(items)), NextCursor: nullCursor(next)}
	for i, h := range items {
		st := coreapi.HoldStatusClosed
		if h.Open {
			st = coreapi.HoldStatusOpen
		}
		out.Items[i] = coreapi.Hold{
			Id: mustUUID(h.ID), TenantId: mustUUID(h.TenantID), Ref: h.Ref, Amount: int64(h.Amount), Captured: int64(h.Captured),
			Released: int64(h.Released), Remaining: int64(h.Remaining()), Status: st, ExpiresAt: nullTime(h.ExpiresAt),
			CreatedAt: h.CreatedAt, ClosedAt: nullTime(h.ClosedAt),
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- top-ups

func topupView(t billing.Topup) coreapi.Topup {
	return coreapi.Topup{
		Id: mustUUID(t.ID), TenantId: mustUUID(t.TenantID), Amount: int64(t.Amount), Method: coreapi.TopupMethod(t.Method),
		Reference: nullString(t.Reference), HasReceipt: t.ReceiptFileID != "", Note: nullString(t.Note),
		Status: coreapi.ApprovalStatus(t.Status), CreatedBy: mustUUID(t.CreatedBy), DecidedBy: nullUUID(t.DecidedBy),
		DecidedAt: nullTime(t.DecidedAt), DecisionNote: nullString(t.DecisionNote),
		LedgerTransactionId: nullUUID(t.LedgerTransactionID), CreatedAt: t.CreatedAt,
	}
}

func (s *Server) ListTopups(ctx context.Context, req coreapi.ListTopupsRequestObject) (coreapi.ListTopupsResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	tid, status := "", ""
	if p.TenantId != nil {
		tid = p.TenantId.String()
	}
	if p.Status != nil {
		status = string(*p.Status)
	}
	items, next, err := s.core.wallet.ListTopups(ctx, s.pool, tid, status, pageLimit(p.Limit), after)
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListTopups200JSONResponse{Items: make([]coreapi.Topup, len(items)), NextCursor: nullCursor(next)}
	for i, t := range items {
		out.Items[i] = topupView(t)
	}
	return out, nil
}

func (s *Server) CreateTopup(ctx context.Context, req coreapi.CreateTopupRequestObject) (coreapi.CreateTopupResponseObject, error) {
	b := req.Body
	if err := s.tenantMustExist(ctx, b.TenantId.String()); err != nil {
		return nil, err
	}
	in := billing.TopupInput{TenantID: b.TenantId.String(), Amount: money.Rial(b.Amount), Method: billing.TopupMethod(b.Method),
		Reference: strOrEmpty(b.Reference), Note: strOrEmpty(b.Note), CreatedBy: ctxAdminID(ctx)}
	if b.ReceiptFileId != nil {
		in.ReceiptFileID = b.ReceiptFileId.String()
	}
	key := billing.IdemKey{AdminID: ctxAdminID(ctx), Operation: "createTopup", Key: req.Params.IdempotencyKey, RequestHash: requestHash(b)}
	t, replay, err := s.core.wallet.CreateTopup(ctx, in, key)
	if err != nil {
		return nil, billingError(err)
	}
	if replay != nil {
		if err := json.Unmarshal(replay, &t); err != nil {
			return nil, err
		}
	}
	return coreapi.CreateTopup201JSONResponse(topupView(t)), nil
}

func (s *Server) UploadTopupReceipt(ctx context.Context, req coreapi.UploadTopupReceiptRequestObject) (coreapi.UploadTopupReceiptResponseObject, error) {
	up, err := readUpload(req.Body, map[string]*string{})
	if err != nil {
		return nil, err
	}
	f, err := s.core.wallet.StoreReceipt(ctx, up.fileName, up.contentType, up.data, up.sha256, ctxAdminID(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.UploadTopupReceipt201JSONResponse{Id: mustUUID(f.ID), FileName: f.FileName,
		ContentType: coreapi.StoredFileContentType(f.ContentType), Size: f.Size, Sha256: f.SHA256, CreatedAt: f.CreatedAt}, nil
}

func (s *Server) GetTopup(ctx context.Context, req coreapi.GetTopupRequestObject) (coreapi.GetTopupResponseObject, error) {
	t, err := s.core.wallet.GetTopup(ctx, s.pool, req.TopupId.String())
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.GetTopup200JSONResponse(topupView(t)), nil
}

func (s *Server) DownloadTopupReceipt(ctx context.Context, req coreapi.DownloadTopupReceiptRequestObject) (coreapi.DownloadTopupReceiptResponseObject, error) {
	f, data, err := s.core.wallet.TopupReceipt(ctx, s.pool, req.TopupId.String())
	if errors.Is(err, billing.ErrFileNotFound) {
		return nil, httpx.NotFound("receipt")
	}
	if err != nil {
		return nil, billingError(err)
	}
	h := coreapi.DownloadTopupReceipt200ResponseHeaders{ContentDisposition: contentDisposition("inline", f.FileName)}
	body, n := bytes.NewReader(data), int64(len(data))
	switch f.ContentType {
	case "application/pdf":
		return coreapi.DownloadTopupReceipt200ApplicationpdfResponse{Body: body, ContentLength: n, Headers: h}, nil
	case "image/png":
		return coreapi.DownloadTopupReceipt200ImagepngResponse{Body: body, ContentLength: n, Headers: h}, nil
	default:
		return coreapi.DownloadTopupReceipt200ImagejpegResponse{Body: body, ContentLength: n, Headers: h}, nil
	}
}

func (s *Server) DecideTopup(ctx context.Context, req coreapi.DecideTopupRequestObject) (coreapi.DecideTopupResponseObject, error) {
	t, err := s.core.wallet.DecideTopup(ctx, req.TopupId.String(), req.Body.Decision == coreapi.DecisionApprove,
		strOrEmpty(req.Body.Note), ctxAdminID(ctx), s.fourEyes)
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.DecideTopup200JSONResponse(topupView(t)), nil
}

// ---------------------------------------------------------------- adjustments

func adjustmentView(a billing.Adjustment) coreapi.Adjustment {
	return coreapi.Adjustment{
		Id: mustUUID(a.ID), TenantId: mustUUID(a.TenantID), Amount: int64(a.Amount), Reason: a.Reason,
		Status: coreapi.ApprovalStatus(a.Status), CreatedBy: mustUUID(a.CreatedBy), DecidedBy: nullUUID(a.DecidedBy),
		DecidedAt: nullTime(a.DecidedAt), DecisionNote: nullString(a.DecisionNote),
		LedgerTransactionId: nullUUID(a.LedgerTransactionID), CreatedAt: a.CreatedAt,
	}
}

func (s *Server) ListAdjustments(ctx context.Context, req coreapi.ListAdjustmentsRequestObject) (coreapi.ListAdjustmentsResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	tid, status := "", ""
	if p.TenantId != nil {
		tid = p.TenantId.String()
	}
	if p.Status != nil {
		status = string(*p.Status)
	}
	items, next, err := s.core.wallet.ListAdjustments(ctx, s.pool, tid, status, pageLimit(p.Limit), after)
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListAdjustments200JSONResponse{Items: make([]coreapi.Adjustment, len(items)), NextCursor: nullCursor(next)}
	for i, a := range items {
		out.Items[i] = adjustmentView(a)
	}
	return out, nil
}

func (s *Server) CreateAdjustment(ctx context.Context, req coreapi.CreateAdjustmentRequestObject) (coreapi.CreateAdjustmentResponseObject, error) {
	b := req.Body
	if b.Amount == 0 {
		e := httpx.Unprocessable("invalid_amount", "amount must not be 0")
		e.Fields = []httpx.FieldError{{Field: "amount", Code: "invalid_amount", Message: "must not be 0"}}
		return nil, e
	}
	if err := s.tenantMustExist(ctx, b.TenantId.String()); err != nil {
		return nil, err
	}
	key := billing.IdemKey{AdminID: ctxAdminID(ctx), Operation: "createAdjustment", Key: req.Params.IdempotencyKey, RequestHash: requestHash(b)}
	a, replay, err := s.core.wallet.CreateAdjustment(ctx, b.TenantId.String(), money.Rial(b.Amount), b.Reason, ctxAdminID(ctx), key)
	if err != nil {
		return nil, billingError(err)
	}
	if replay != nil {
		if err := json.Unmarshal(replay, &a); err != nil {
			return nil, err
		}
	}
	return coreapi.CreateAdjustment201JSONResponse(adjustmentView(a)), nil
}

func (s *Server) GetAdjustment(ctx context.Context, req coreapi.GetAdjustmentRequestObject) (coreapi.GetAdjustmentResponseObject, error) {
	a, err := s.core.wallet.GetAdjustment(ctx, s.pool, req.AdjustmentId.String())
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.GetAdjustment200JSONResponse(adjustmentView(a)), nil
}

func (s *Server) DecideAdjustment(ctx context.Context, req coreapi.DecideAdjustmentRequestObject) (coreapi.DecideAdjustmentResponseObject, error) {
	a, err := s.core.wallet.DecideAdjustment(ctx, req.AdjustmentId.String(), req.Body.Decision == coreapi.DecisionApprove,
		strOrEmpty(req.Body.Note), ctxAdminID(ctx), s.fourEyes)
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.DecideAdjustment200JSONResponse(adjustmentView(a)), nil
}

// ---------------------------------------------------------------- price lists

func priceItemsIn(in []coreapi.PriceItem) []billing.Item {
	out := make([]billing.Item, len(in))
	for i, it := range in {
		out[i] = billing.Item{Channel: billing.Channel(it.Channel), Operator: string(it.Operator), Encoding: string(it.Encoding),
			LineClass: string(it.LineClass), Unit: money.Rial(it.UnitNet)}
	}
	return out
}

func priceItemsOut(in []billing.Item) []coreapi.PriceItem {
	out := make([]coreapi.PriceItem, len(in))
	for i, it := range in {
		out[i] = coreapi.PriceItem{Channel: coreapi.PriceChannel(it.Channel), Operator: coreapi.PriceOperator(it.Operator),
			Encoding: coreapi.PriceEncoding(it.Encoding), LineClass: coreapi.PriceLineClass(it.LineClass), UnitNet: int64(it.Unit)}
	}
	return out
}

func versionView(v billing.PriceListVersion) coreapi.PriceListVersion {
	return coreapi.PriceListVersion{Id: mustUUID(v.ID), PriceListId: mustUUID(v.PriceListID), Version: v.Version,
		EffectiveFrom: v.EffectiveFrom, Items: priceItemsOut(v.Items), Note: nullString(v.Note),
		CreatedBy: uuidOrNil(v.CreatedBy), CreatedAt: v.CreatedAt}
}

// uuidOrNil returns the nil UUID for "" (rows created by the system).
func uuidOrNil(s string) openapi_types.UUID {
	if s == "" {
		return openapi_types.UUID{}
	}
	return mustUUID(s)
}

func priceListView(pl billing.PriceList) coreapi.PriceList {
	out := coreapi.PriceList{Id: mustUUID(pl.ID), Name: pl.Name, IsDefault: pl.IsDefault, CreatedAt: pl.CreatedAt, UpdatedAt: pl.UpdatedAt}
	if pl.Effective != nil {
		v := versionView(*pl.Effective)
		out.Effective = &v
	}
	if pl.Next != nil {
		v := versionView(*pl.Next)
		out.Next = &v
	}
	return out
}

// itemsError maps item validation to field errors.
func itemsError(field string, items []billing.Item) error {
	idx, err := billing.ValidateItems(items)
	if err == nil {
		return nil
	}
	if errors.Is(err, billing.ErrDuplicatePriceItem) {
		e := billingError(err).(*httpx.Error)
		e.Fields = []httpx.FieldError{{Field: field + "." + itoa(idx), Code: "duplicate_price_item", Message: "duplicates an earlier item"}}
		return e
	}
	return fieldErr(field+"."+itoa(idx), "invalid_value", "is invalid")
}

func (s *Server) ListPriceLists(ctx context.Context, req coreapi.ListPriceListsRequestObject) (coreapi.ListPriceListsResponseObject, error) {
	after, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.pricing.ListPriceLists(ctx, s.pool, strOrEmpty(req.Params.Q), pageLimit(req.Params.Limit), after)
	if errors.Is(err, billing.ErrInvalidRequest) {
		return nil, badCursor()
	}
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListPriceLists200JSONResponse{Items: make([]coreapi.PriceListSummary, len(items)), NextCursor: nullCursor(next)}
	for i, pl := range items {
		sum := coreapi.PriceListSummary{Id: mustUUID(pl.ID), Name: pl.Name, IsDefault: pl.IsDefault, CreatedAt: pl.CreatedAt,
			UpdatedAt: pl.UpdatedAt, EffectiveVersion: nullable.NewNullNullable[int](), NextEffectiveFrom: nullable.NewNullNullable[time.Time]()}
		if pl.Effective != nil {
			sum.EffectiveVersion.Set(pl.Effective.Version)
		}
		if pl.Next != nil {
			sum.NextEffectiveFrom.Set(pl.Next.EffectiveFrom)
		}
		out.Items[i] = sum
	}
	return out, nil
}

func (s *Server) CreatePriceList(ctx context.Context, req coreapi.CreatePriceListRequestObject) (coreapi.CreatePriceListResponseObject, error) {
	b := req.Body
	items := priceItemsIn(b.Items)
	if err := itemsError("items", items); err != nil {
		return nil, err
	}
	pl, err := s.core.pricing.CreatePriceList(ctx, b.Name, b.IsDefault != nil && *b.IsDefault, timeOrZero(b.EffectiveFrom), items, ctxAdminID(ctx))
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.CreatePriceList201JSONResponse(priceListView(pl)), nil
}

func (s *Server) GetPriceList(ctx context.Context, req coreapi.GetPriceListRequestObject) (coreapi.GetPriceListResponseObject, error) {
	pl, err := s.core.pricing.GetPriceList(ctx, s.pool, req.PriceListId.String(), timeOrZero(req.Params.At))
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.GetPriceList200JSONResponse(priceListView(pl)), nil
}

func (s *Server) UpdatePriceList(ctx context.Context, req coreapi.UpdatePriceListRequestObject) (coreapi.UpdatePriceListResponseObject, error) {
	pl, err := s.core.pricing.UpdatePriceList(ctx, req.PriceListId.String(), req.Body.Name, req.Body.IsDefault)
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.UpdatePriceList200JSONResponse(priceListView(pl)), nil
}

func (s *Server) ListPriceListVersions(ctx context.Context, req coreapi.ListPriceListVersionsRequestObject) (coreapi.ListPriceListVersionsResponseObject, error) {
	after, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.pricing.ListVersions(ctx, s.pool, req.PriceListId.String(), pageLimit(req.Params.Limit), after)
	if errors.Is(err, billing.ErrInvalidRequest) {
		return nil, badCursor()
	}
	if err != nil {
		return nil, billingError(err)
	}
	out := coreapi.ListPriceListVersions200JSONResponse{Items: make([]coreapi.PriceListVersion, len(items)), NextCursor: nullCursor(next)}
	for i, v := range items {
		out.Items[i] = versionView(v)
	}
	return out, nil
}

func (s *Server) CreatePriceListVersion(ctx context.Context, req coreapi.CreatePriceListVersionRequestObject) (coreapi.CreatePriceListVersionResponseObject, error) {
	b := req.Body
	items := priceItemsIn(b.Items)
	if err := itemsError("items", items); err != nil {
		return nil, err
	}
	v, err := s.core.pricing.CreateVersion(ctx, req.PriceListId.String(), timeOrZero(b.EffectiveFrom), items, strOrEmpty(b.Note), ctxAdminID(ctx))
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.CreatePriceListVersion201JSONResponse(versionView(v)), nil
}

func taxView(t billing.TaxRate, current string) coreapi.TaxRate {
	return coreapi.TaxRate{Id: mustUUID(t.ID), EffectiveFrom: t.EffectiveFrom, VatBasisPoints: t.VATBasisPoints,
		LevyPerPart: int64(t.LevyPerPart), Current: t.ID == current, Note: nullString(t.Note),
		CreatedBy: uuidOrNil(t.CreatedBy), CreatedAt: t.CreatedAt}
}

func (s *Server) ListTaxRates(ctx context.Context, req coreapi.ListTaxRatesRequestObject) (coreapi.ListTaxRatesResponseObject, error) {
	after, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.pricing.ListTaxRates(ctx, s.pool, pageLimit(req.Params.Limit), after)
	if errors.Is(err, billing.ErrInvalidRequest) {
		return nil, badCursor()
	}
	if err != nil {
		return nil, err
	}
	cur, err := s.core.pricing.CurrentTaxRateID(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	out := coreapi.ListTaxRates200JSONResponse{Items: make([]coreapi.TaxRate, len(items)), NextCursor: nullCursor(next)}
	for i, t := range items {
		out.Items[i] = taxView(t, cur)
	}
	return out, nil
}

func (s *Server) CreateTaxRate(ctx context.Context, req coreapi.CreateTaxRateRequestObject) (coreapi.CreateTaxRateResponseObject, error) {
	b := req.Body
	t, err := s.core.pricing.CreateTaxRate(ctx, timeOrZero(b.EffectiveFrom), b.VatBasisPoints, money.Rial(b.LevyPerPart), strOrEmpty(b.Note), ctxAdminID(ctx))
	if err != nil {
		return nil, billingError(err)
	}
	cur, err := s.core.pricing.CurrentTaxRateID(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CreateTaxRate201JSONResponse(taxView(t, cur)), nil
}

// ---------------------------------------------------------------- provider costs

func costItemsIn(in []coreapi.ProviderCostItem) []billing.Item {
	out := make([]billing.Item, len(in))
	for i, it := range in {
		out[i] = billing.Item{Channel: billing.Channel(it.Channel), Operator: string(it.Operator), Encoding: string(it.Encoding),
			LineClass: string(it.LineClass), Unit: money.Rial(it.UnitCost)}
	}
	return out
}

func costView(v billing.CostVersion) coreapi.ProviderCostVersion {
	items := make([]coreapi.ProviderCostItem, len(v.Items))
	for i, it := range v.Items {
		items[i] = coreapi.ProviderCostItem{Channel: coreapi.PriceChannel(it.Channel), Operator: coreapi.PriceOperator(it.Operator),
			Encoding: coreapi.PriceEncoding(it.Encoding), LineClass: coreapi.PriceLineClass(it.LineClass), UnitCost: int64(it.Unit)}
	}
	return coreapi.ProviderCostVersion{Id: mustUUID(v.ID), ProviderAccountId: mustUUID(v.ProviderAccountID), Version: v.Version,
		EffectiveFrom: v.EffectiveFrom, Items: items, Note: nullString(v.Note), CreatedBy: uuidOrNil(v.CreatedBy), CreatedAt: v.CreatedAt}
}

func (s *Server) accountMustExist(ctx context.Context, id string) error {
	missing, err := s.core.accounts.MissingIDs(ctx, s.pool, []string{id})
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return httpx.NotFound("provider account")
	}
	return nil
}

func (s *Server) ListProviderCostVersions(ctx context.Context, req coreapi.ListProviderCostVersionsRequestObject) (coreapi.ListProviderCostVersionsResponseObject, error) {
	if err := s.accountMustExist(ctx, req.ProviderAccountId.String()); err != nil {
		return nil, err
	}
	after, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.core.pricing.ListCostVersions(ctx, s.pool, req.ProviderAccountId.String(), pageLimit(req.Params.Limit), after)
	if errors.Is(err, billing.ErrInvalidRequest) {
		return nil, badCursor()
	}
	if err != nil {
		return nil, err
	}
	out := coreapi.ListProviderCostVersions200JSONResponse{Items: make([]coreapi.ProviderCostVersion, len(items)), NextCursor: nullCursor(next)}
	for i, v := range items {
		out.Items[i] = costView(v)
	}
	return out, nil
}

func (s *Server) CreateProviderCostVersion(ctx context.Context, req coreapi.CreateProviderCostVersionRequestObject) (coreapi.CreateProviderCostVersionResponseObject, error) {
	if err := s.accountMustExist(ctx, req.ProviderAccountId.String()); err != nil {
		return nil, err
	}
	b := req.Body
	items := costItemsIn(b.Items)
	if err := itemsError("items", items); err != nil {
		return nil, err
	}
	v, err := s.core.pricing.CreateCostVersion(ctx, req.ProviderAccountId.String(), timeOrZero(b.EffectiveFrom), items, strOrEmpty(b.Note), ctxAdminID(ctx))
	if err != nil {
		return nil, billingError(err)
	}
	return coreapi.CreateProviderCostVersion201JSONResponse(costView(v)), nil
}
