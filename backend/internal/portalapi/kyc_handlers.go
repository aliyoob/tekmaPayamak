package portalapi

// Handlers of the kyc tag (docs/customer-panel-plan.md §4). Every call acts
// on the active account (tenantOf); ids of another account answer 404.

import (
	"context"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/portalapi/portalgen"
)

func (s *Server) kycUserID(ctx context.Context) string {
	if p := principalFrom(ctx); p != nil {
		return p.UserID
	}
	return ""
}

// GetKyc: GET /kyc.
func (s *Server) GetKyc(ctx context.Context, _ portalgen.GetKycRequestObject) (portalgen.GetKycResponseObject, error) {
	st, err := s.kyc.kyc.State(ctx, tenantOf(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.GetKyc200JSONResponse(kycStateOut(st)), nil
}

// LookupPostalCode: POST /kyc/postal-lookup.
func (s *Server) LookupPostalCode(ctx context.Context, req portalgen.LookupPostalCodeRequestObject) (portalgen.LookupPostalCodeResponseObject, error) {
	a, err := s.kyc.kyc.LookupPostal(ctx, tenantOf(ctx), req.Body.PostalCode)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.LookupPostalCode200JSONResponse{PostalCode: a.PostalCode, Province: a.Province, City: a.City, Line: a.Line}, nil
}

// SubmitKycPerson: POST /kyc/person.
func (s *Server) SubmitKycPerson(ctx context.Context, req portalgen.SubmitKycPersonRequestObject) (portalgen.SubmitKycPersonResponseObject, error) {
	ri := reqInfoFrom(ctx)
	st, err := s.kyc.kyc.SubmitPerson(ctx, kyc.PersonInput{TenantID: tenantOf(ctx), UserID: s.kycUserID(ctx),
		NationalCode: req.Body.NationalCode, BirthDate: req.Body.BirthDate, PostalCode: req.Body.PostalCode,
		IP: ri.ip, UserAgent: ri.userAgent})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.SubmitKycPerson202JSONResponse(kycStateOut(st)), nil
}

// SubmitKycCompany: POST /kyc/company.
func (s *Server) SubmitKycCompany(ctx context.Context, req portalgen.SubmitKycCompanyRequestObject) (portalgen.SubmitKycCompanyResponseObject, error) {
	ri := reqInfoFrom(ctx)
	st, err := s.kyc.kyc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: tenantOf(ctx), UserID: s.kycUserID(ctx),
		NationalID: req.Body.NationalId, EconomicCode: strOrEmpty(req.Body.EconomicCode), IP: ri.ip, UserAgent: ri.userAgent})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.SubmitKycCompany202JSONResponse(kycStateOut(st)), nil
}

// StartLiveness: POST /kyc/liveness/sessions.
func (s *Server) StartLiveness(ctx context.Context, _ portalgen.StartLivenessRequestObject) (portalgen.StartLivenessResponseObject, error) {
	l, err := s.kyc.kyc.StartLiveness(ctx, tenantOf(ctx), s.kycUserID(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.StartLiveness201JSONResponse(kycLivenessOut(l)), nil
}

// CompleteLiveness: POST /kyc/liveness/sessions/{livenessId} (multipart file).
func (s *Server) CompleteLiveness(ctx context.Context, req portalgen.CompleteLivenessRequestObject) (portalgen.CompleteLivenessResponseObject, error) {
	up, err := kycReadUpload(req.Body)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	l, err := s.kyc.kyc.CompleteLiveness(ctx, tenantOf(ctx), uuid.UUID(req.LivenessId).String(), kyc.File{Name: up.name, Content: up.content})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.CompleteLiveness200JSONResponse(kycLivenessOut(l)), nil
}

// ListKycDocuments: GET /kyc/documents (bounded list).
func (s *Server) ListKycDocuments(ctx context.Context, _ portalgen.ListKycDocumentsRequestObject) (portalgen.ListKycDocumentsResponseObject, error) {
	docs, err := s.kyc.kyc.ListDocuments(ctx, tenantOf(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	out := portalgen.ListKycDocuments200JSONResponse{Items: make([]portalgen.KycDocument, len(docs)),
		NextCursor: nullable.NewNullNullable[string]()}
	for i, d := range docs {
		out.Items[i] = kycDocumentOut(d)
	}
	return out, nil
}

// UploadKycDocument: POST /kyc/documents (multipart type + file).
func (s *Server) UploadKycDocument(ctx context.Context, req portalgen.UploadKycDocumentRequestObject) (portalgen.UploadKycDocumentResponseObject, error) {
	up, err := kycReadUpload(req.Body)
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	typ := up.fields["type"]
	if !portalgen.KycDocumentType(typ).Valid() {
		return nil, kycField("validation_failed", "Validation failed", "type", "invalid_value", "is not an allowed value")
	}
	d, err := s.kyc.kyc.UploadDocument(ctx, tenantOf(ctx), s.kycUserID(ctx), typ, kyc.File{Name: up.name, Content: up.content})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.UploadKycDocument201JSONResponse(kycDocumentOut(d)), nil
}

// DeleteKycDocument: DELETE /kyc/documents/{documentId}.
func (s *Server) DeleteKycDocument(ctx context.Context, req portalgen.DeleteKycDocumentRequestObject) (portalgen.DeleteKycDocumentResponseObject, error) {
	if err := s.kyc.kyc.DeleteDocument(ctx, tenantOf(ctx), uuid.UUID(req.DocumentId).String()); err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.DeleteKycDocument204Response{}, nil
}

// GetCommitment: GET /kyc/commitment.
func (s *Server) GetCommitment(ctx context.Context, _ portalgen.GetCommitmentRequestObject) (portalgen.GetCommitmentResponseObject, error) {
	c, err := s.kyc.kyc.Commitment(ctx, tenantOf(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.GetCommitment200JSONResponse{Version: c.Version, Text: c.Text, SignedAt: kycNullTime(c.SignedAt)}, nil
}

// AcceptCommitment: POST /kyc/commitment. Without a body the code is sent
// (202 OtpChallenge); with challengeId and code the letter is signed.
func (s *Server) AcceptCommitment(ctx context.Context, req portalgen.AcceptCommitmentRequestObject) (portalgen.AcceptCommitmentResponseObject, error) {
	ri := reqInfoFrom(ctx)
	if req.Body == nil {
		ch, err := s.kyc.kyc.StartCommitment(ctx, tenantOf(ctx), ri.ip)
		if err != nil {
			return nil, kycErr(ctx, err)
		}
		return portalgen.AcceptCommitment202JSONResponse{ChallengeId: kycUUID(ch.ID), ExpiresInSeconds: int(ch.ExpiresIn.Seconds()),
			ResendInSeconds: int(ch.ResendIn.Seconds()), CodeLength: ch.CodeLength}, nil
	}
	st, err := s.kyc.kyc.AcceptCommitment(ctx, kyc.CommitmentInput{TenantID: tenantOf(ctx), UserID: s.kycUserID(ctx),
		ChallengeID: uuid.UUID(req.Body.ChallengeId).String(), Code: req.Body.Code, IP: ri.ip, UserAgent: ri.userAgent})
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.AcceptCommitment200JSONResponse(kycStateOut(st)), nil
}

// SubmitKycReview: POST /kyc/submit.
func (s *Server) SubmitKycReview(ctx context.Context, _ portalgen.SubmitKycReviewRequestObject) (portalgen.SubmitKycReviewResponseObject, error) {
	st, err := s.kyc.kyc.SubmitReview(ctx, tenantOf(ctx), s.kycUserID(ctx))
	if err != nil {
		return nil, kycErr(ctx, err)
	}
	return portalgen.SubmitKycReview200JSONResponse(kycStateOut(st)), nil
}
