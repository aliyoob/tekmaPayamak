package portalapi

// Handlers of the wallet tag (docs/customer-panel-plan.md §8): balance,
// ledger, prices, online payments, bank-transfer top-ups and invoices.
// Every call acts on the active account (tenantOf).

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/portalapi/portalgen"
)

// GetWallet: GET /wallet.
func (s *Server) GetWallet(ctx context.Context, _ portalgen.GetWalletRequestObject) (portalgen.GetWalletResponseObject, error) {
	w, err := s.kyc.pay.Wallet(ctx, tenantOf(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.GetWallet200JSONResponse{Available: int64(w.Available), Held: int64(w.Held), Currency: portalgen.WalletCurrencyIRR,
		TopupMin: int64(w.TopupMin), TopupMax: int64(w.TopupMax), LowBalance: w.LowBalance}, nil
}

// ListLedger: GET /wallet/ledger.
func (s *Server) ListLedger(ctx context.Context, req portalgen.ListLedgerRequestObject) (portalgen.ListLedgerResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	var from, to time.Time
	if p.From != nil {
		from = *p.From
	}
	if p.To != nil {
		to = *p.To
	}
	items, next, err := s.kyc.wallet.ListEntries(ctx, s.pool, tenantOf(ctx), from, to, pageLimit(p.Limit), after)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.ListLedger200JSONResponse{Items: make([]portalgen.LedgerEntry, len(items)), NextCursor: kycNextCursor(next)}
	for i, e := range items {
		out.Items[i] = portalgen.LedgerEntry{Id: kycUUID(e.ID), Account: portalgen.LedgerEntryAccount(e.Account), Amount: int64(e.Amount),
			Kind: e.Kind, Ref: kycNullStr(e.Ref), Memo: kycNullStr(e.Memo), CreatedAt: e.CreatedAt}
	}
	return out, nil
}

// GetPriceList: GET /price-list (the account's list in effect now, with
// VAT and the levy per unit; an empty list when none is configured).
func (s *Server) GetPriceList(ctx context.Context, _ portalgen.GetPriceListRequestObject) (portalgen.GetPriceListResponseObject, error) {
	pl, err := s.kyc.pricing.TenantPrices(ctx, s.pool, tenantOf(ctx), time.Time{})
	if errors.Is(err, billing.ErrNoPrice) {
		return portalgen.GetPriceList200JSONResponse{Items: []portalgen.PriceRow{}}, nil
	}
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.GetPriceList200JSONResponse{Name: pl.Name, VatPercent: float32(pl.VATBasisPoints) / 100,
		LevyPerPart: int64(pl.LevyPerPart), Items: make([]portalgen.PriceRow, len(pl.Items))}
	for i, it := range pl.Items {
		out.Items[i] = portalgen.PriceRow{Channel: portalgen.PriceRowChannel(it.Channel), Operator: portalgen.PriceRowOperator(it.Operator),
			Encoding: portalgen.PriceRowEncoding(it.Encoding), LineClass: portalgen.PriceRowLineClass(it.LineClass),
			UnitNet: int64(it.Unit), UnitVat: int64(it.VAT), Levy: int64(it.Levy), UnitTotal: int64(it.Total)}
	}
	return out, nil
}

// ListPayments: GET /payments.
func (s *Server) ListPayments(ctx context.Context, req portalgen.ListPaymentsRequestObject) (portalgen.ListPaymentsResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.kyc.pay.List(ctx, payments.PaymentFilter{TenantID: tenantOf(ctx)}, pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.ListPayments200JSONResponse{Items: make([]portalgen.Payment, len(items)), NextCursor: kycNextCursor(next)}
	for i, p := range items {
		out.Items[i] = walletPaymentOut(p)
	}
	return out, nil
}

// CreatePayment: POST /payments (Idempotency-Key).
func (s *Server) CreatePayment(ctx context.Context, req portalgen.CreatePaymentRequestObject) (portalgen.CreatePaymentResponseObject, error) {
	p, err := s.kyc.pay.Create(ctx, payments.CreateInput{TenantID: tenantOf(ctx), UserID: s.kycUserID(ctx),
		Amount: money.Rial(req.Body.Amount), IdempotencyKey: req.Params.IdempotencyKey, IP: reqInfoFrom(ctx).ip})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.CreatePayment201JSONResponse(walletPaymentOut(p)), nil
}

// GetPayment: GET /payments/{paymentId}.
func (s *Server) GetPayment(ctx context.Context, req portalgen.GetPaymentRequestObject) (portalgen.GetPaymentResponseObject, error) {
	p, err := s.kyc.pay.Get(ctx, tenantOf(ctx), uuid.UUID(req.PaymentId).String())
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.GetPayment200JSONResponse(walletPaymentOut(p)), nil
}

// VerifyPayment: POST /payments/{paymentId}/verify.
func (s *Server) VerifyPayment(ctx context.Context, req portalgen.VerifyPaymentRequestObject) (portalgen.VerifyPaymentResponseObject, error) {
	p, err := s.kyc.pay.Verify(ctx, tenantOf(ctx), uuid.UUID(req.PaymentId).String())
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.VerifyPayment200JSONResponse(walletPaymentOut(p)), nil
}

// ListTopups: GET /topups.
func (s *Server) ListTopups(ctx context.Context, req portalgen.ListTopupsRequestObject) (portalgen.ListTopupsResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.kyc.pay.ListTopups(ctx, tenantOf(ctx), pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.ListTopups200JSONResponse{Items: make([]portalgen.Topup, len(items)), NextCursor: kycNextCursor(next)}
	for i, t := range items {
		out.Items[i] = walletTopupOut(t)
	}
	return out, nil
}

// CreateTopup: POST /topups (Idempotency-Key).
func (s *Server) CreateTopup(ctx context.Context, req portalgen.CreateTopupRequestObject) (portalgen.CreateTopupResponseObject, error) {
	b := req.Body
	t, err := s.kyc.pay.CreateTopup(ctx, payments.TopupInput{TenantID: tenantOf(ctx), UserID: s.kycUserID(ctx), Amount: money.Rial(b.Amount),
		Reference: b.Reference, PaidAt: b.PaidAt, ReceiptFileID: uuid.UUID(b.ReceiptFileId).String(),
		IdempotencyKey: req.Params.IdempotencyKey})
	if errors.Is(err, payments.ErrInvalidInput) {
		e := validationFailed()
		e.Detail = "paidAt must be within the last 90 days and not in the future; amount at most 10,000,000,000 rial"
		return nil, e
	}
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.CreateTopup201JSONResponse(walletTopupOut(t)), nil
}

// UploadTopupReceipt: POST /topups/receipts (multipart file).
func (s *Server) UploadTopupReceipt(ctx context.Context, req portalgen.UploadTopupReceiptRequestObject) (portalgen.UploadTopupReceiptResponseObject, error) {
	up, err := kycReadUpload(req.Body)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	f, err := s.kyc.pay.UploadReceipt(ctx, tenantOf(ctx), s.kycUserID(ctx), kyc.CleanFileName(up.name), up.content)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.UploadTopupReceipt201JSONResponse{Id: kycUUID(f.ID), FileName: f.FileName,
		ContentType: portalgen.StoredFileContentType(f.ContentType), Size: f.Size, CreatedAt: f.CreatedAt}, nil
}

// ListInvoices: GET /invoices.
func (s *Server) ListInvoices(ctx context.Context, req portalgen.ListInvoicesRequestObject) (portalgen.ListInvoicesResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.kyc.pay.ListInvoices(ctx, tenantOf(ctx), pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.ListInvoices200JSONResponse{Items: make([]portalgen.Invoice, len(items)), NextCursor: kycNextCursor(next)}
	for i, inv := range items {
		out.Items[i] = walletInvoiceOut(inv)
	}
	return out, nil
}

// GetInvoice: GET /invoices/{invoiceId}.
func (s *Server) GetInvoice(ctx context.Context, req portalgen.GetInvoiceRequestObject) (portalgen.GetInvoiceResponseObject, error) {
	inv, err := s.kyc.pay.GetInvoice(ctx, tenantOf(ctx), uuid.UUID(req.InvoiceId).String())
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.GetInvoice200JSONResponse(walletInvoiceOut(inv)), nil
}
