package portalapi

// Generated stubs: the area owner replaces this file with real handlers.

import (
	"context"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/portalapi/portalgen"
)

// kycArea holds the services of the kyc, wallet operations.
type kycArea struct{}

func newKycArea(s *Server, a *app.App) (*kycArea, error) {
	_, _ = s, a
	return &kycArea{}, nil
}

// GetKyc: GET /kyc — KYC level, status, steps and what comes next
func (s *Server) GetKyc(_ context.Context, _ portalgen.GetKycRequestObject) (portalgen.GetKycResponseObject, error) {
	return nil, errNotImplemented
}

// GetCommitment: GET /kyc/commitment — The current commitment letter text and whether it was accepted
func (s *Server) GetCommitment(_ context.Context, _ portalgen.GetCommitmentRequestObject) (portalgen.GetCommitmentResponseObject, error) {
	return nil, errNotImplemented
}

// AcceptCommitment: POST /kyc/commitment — Sign the commitment letter with a code sent to the owner's mobile
func (s *Server) AcceptCommitment(_ context.Context, _ portalgen.AcceptCommitmentRequestObject) (portalgen.AcceptCommitmentResponseObject, error) {
	return nil, errNotImplemented
}

// SubmitKycCompany: POST /kyc/company — Register the company of a company account
func (s *Server) SubmitKycCompany(_ context.Context, _ portalgen.SubmitKycCompanyRequestObject) (portalgen.SubmitKycCompanyResponseObject, error) {
	return nil, errNotImplemented
}

// ListKycDocuments: GET /kyc/documents — Uploaded KYC documents
func (s *Server) ListKycDocuments(_ context.Context, _ portalgen.ListKycDocumentsRequestObject) (portalgen.ListKycDocumentsResponseObject, error) {
	return nil, errNotImplemented
}

// UploadKycDocument: POST /kyc/documents — Upload a KYC document (JPEG, PNG or PDF, at most 10 MB)
func (s *Server) UploadKycDocument(_ context.Context, _ portalgen.UploadKycDocumentRequestObject) (portalgen.UploadKycDocumentResponseObject, error) {
	return nil, errNotImplemented
}

// DeleteKycDocument: DELETE /kyc/documents/{documentId} — Remove a document that is not accepted yet
func (s *Server) DeleteKycDocument(_ context.Context, _ portalgen.DeleteKycDocumentRequestObject) (portalgen.DeleteKycDocumentResponseObject, error) {
	return nil, errNotImplemented
}

// StartLiveness: POST /kyc/liveness/sessions — Start a liveness check for level 2
func (s *Server) StartLiveness(_ context.Context, _ portalgen.StartLivenessRequestObject) (portalgen.StartLivenessResponseObject, error) {
	return nil, errNotImplemented
}

// CompleteLiveness: POST /kyc/liveness/sessions/{livenessId} — Upload the selfie video or photo of a liveness session
func (s *Server) CompleteLiveness(_ context.Context, _ portalgen.CompleteLivenessRequestObject) (portalgen.CompleteLivenessResponseObject, error) {
	return nil, errNotImplemented
}

// SubmitKycPerson: POST /kyc/person — Start level-1 verification of the account holder (or company representative)
func (s *Server) SubmitKycPerson(_ context.Context, _ portalgen.SubmitKycPersonRequestObject) (portalgen.SubmitKycPersonResponseObject, error) {
	return nil, errNotImplemented
}

// LookupPostalCode: POST /kyc/postal-lookup — Address of a postal code (for the user to confirm)
func (s *Server) LookupPostalCode(_ context.Context, _ portalgen.LookupPostalCodeRequestObject) (portalgen.LookupPostalCodeResponseObject, error) {
	return nil, errNotImplemented
}

// SubmitKycReview: POST /kyc/submit — Send the case to manual review
func (s *Server) SubmitKycReview(_ context.Context, _ portalgen.SubmitKycReviewRequestObject) (portalgen.SubmitKycReviewResponseObject, error) {
	return nil, errNotImplemented
}

// ListInvoices: GET /invoices — Invoices of paid top-ups
func (s *Server) ListInvoices(_ context.Context, _ portalgen.ListInvoicesRequestObject) (portalgen.ListInvoicesResponseObject, error) {
	return nil, errNotImplemented
}

// GetInvoice: GET /invoices/{invoiceId} — One invoice with seller and buyer details (printable)
func (s *Server) GetInvoice(_ context.Context, _ portalgen.GetInvoiceRequestObject) (portalgen.GetInvoiceResponseObject, error) {
	return nil, errNotImplemented
}

// ListPayments: GET /payments — Online payments
func (s *Server) ListPayments(_ context.Context, _ portalgen.ListPaymentsRequestObject) (portalgen.ListPaymentsResponseObject, error) {
	return nil, errNotImplemented
}

// CreatePayment: POST /payments — Start an online top-up; redirect the browser to `redirectUrl`
func (s *Server) CreatePayment(_ context.Context, _ portalgen.CreatePaymentRequestObject) (portalgen.CreatePaymentResponseObject, error) {
	return nil, errNotImplemented
}

// GetPayment: GET /payments/{paymentId} — One payment
func (s *Server) GetPayment(_ context.Context, _ portalgen.GetPaymentRequestObject) (portalgen.GetPaymentResponseObject, error) {
	return nil, errNotImplemented
}

// VerifyPayment: POST /payments/{paymentId}/verify — Confirm a payment with the gateway after the browser returns
func (s *Server) VerifyPayment(_ context.Context, _ portalgen.VerifyPaymentRequestObject) (portalgen.VerifyPaymentResponseObject, error) {
	return nil, errNotImplemented
}

// GetPriceList: GET /price-list — The account's prices with VAT and levy
func (s *Server) GetPriceList(_ context.Context, _ portalgen.GetPriceListRequestObject) (portalgen.GetPriceListResponseObject, error) {
	return nil, errNotImplemented
}

// ListTopups: GET /topups — Bank transfer top-ups submitted with a receipt
func (s *Server) ListTopups(_ context.Context, _ portalgen.ListTopupsRequestObject) (portalgen.ListTopupsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateTopup: POST /topups — Report a bank transfer with its receipt for review
func (s *Server) CreateTopup(_ context.Context, _ portalgen.CreateTopupRequestObject) (portalgen.CreateTopupResponseObject, error) {
	return nil, errNotImplemented
}

// UploadTopupReceipt: POST /topups/receipts — Upload a transfer receipt (JPEG, PNG or PDF, at most 10 MB)
func (s *Server) UploadTopupReceipt(_ context.Context, _ portalgen.UploadTopupReceiptRequestObject) (portalgen.UploadTopupReceiptResponseObject, error) {
	return nil, errNotImplemented
}

// GetWallet: GET /wallet — Balance, reserved amount and top-up limits
func (s *Server) GetWallet(_ context.Context, _ portalgen.GetWalletRequestObject) (portalgen.GetWalletResponseObject, error) {
	return nil, errNotImplemented
}

// ListLedger: GET /wallet/ledger — Wallet entries (top-ups, holds, charges, refunds)
func (s *Server) ListLedger(_ context.Context, _ portalgen.ListLedgerRequestObject) (portalgen.ListLedgerResponseObject, error) {
	return nil, errNotImplemented
}
