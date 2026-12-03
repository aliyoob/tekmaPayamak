package adminapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/tenant"
)

func tenantError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tenant.ErrNotFound):
		return httpx.NotFound("tenant")
	case errors.Is(err, tenant.ErrExists):
		return httpx.Conflict("tenant_exists", "A tenant with this national id exists")
	case errors.Is(err, tenant.ErrKYCRequired):
		return httpx.Conflict(tenant.CodeKYCRequired, "KYC must be verified first")
	case errors.Is(err, tenant.ErrInvalidKYCTransition):
		return httpx.Conflict("invalid_kyc_transition", "KYC cannot move to that state from its current one")
	case errors.Is(err, tenant.ErrKYCDocumentsMissing):
		return httpx.Conflict("kyc_documents_missing", "Upload at least one KYC document first")
	case errors.Is(err, tenant.ErrKYCAlreadyVerified):
		return httpx.Conflict("kyc_already_verified", "KYC is already verified")
	case errors.Is(err, tenant.ErrNoteRequired):
		e := httpx.Unprocessable("note_required", "A note of at least 3 characters is required to reject")
		e.Fields = []httpx.FieldError{{Field: "note", Code: "required", Message: "is required when rejecting"}}
		return e
	case errors.Is(err, tenant.ErrDocumentNotFound):
		return httpx.NotFound("KYC document")
	case errors.Is(err, tenant.ErrAPIKeyNotFound):
		return httpx.NotFound("API key")
	case errors.Is(err, tenant.ErrAPIKeyRevoked):
		return httpx.Conflict("api_key_revoked", "The API key is revoked")
	case errors.Is(err, tenant.ErrInvalidInput):
		return validationFailed(httpx.FieldError{Code: "invalid_value", Message: "invalid input"})
	}
	return err
}

func fieldErr(field, code, msg string) *httpx.Error {
	return validationFailed(httpx.FieldError{Field: field, Code: code, Message: msg})
}

func normalizeMobileField(field, v string) (string, error) {
	m, err := msisdn.Normalize(v)
	if err != nil {
		return "", fieldErr(field, "invalid_value", "is not a valid Iranian mobile number")
	}
	return m, nil
}

func tenantView(r tenant.Record) coreapi.Tenant {
	out := coreapi.Tenant{
		Id: mustUUID(r.ID), Name: r.Name, Type: coreapi.TenantType(r.Type), ContactMobile: r.ContactMobile,
		Status: coreapi.TenantStatus(r.Status), KycStatus: coreapi.KycStatus(r.KYCStatus),
		RefundUndelivered: r.RefundUndelivered, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		NationalId: nullString(r.NationalID), ContactName: nullString(r.ContactName), ContactEmail: nullString(r.ContactEmail),
		KycNote: nullString(r.KYCNote), KycReviewedAt: nullTime(r.KYCReviewedAt), KycReviewedBy: nullUUID(r.KYCReviewedBy),
		PriceListId: nullUUID(r.PriceListID), Note: nullString(r.Note),
	}
	level := r.KYCLevel
	out.KycLevel = &level
	out.DailyMessageLimit = nullable.NewNullNullable[int64]()
	if r.DailyMessageLimit != nil {
		out.DailyMessageLimit.Set(*r.DailyMessageLimit)
	}
	out.MaxTps = nullable.NewNullNullable[int]()
	if r.MaxTPS != nil {
		out.MaxTps.Set(*r.MaxTPS)
	}
	return out
}

func (s *Server) checkPriceList(ctx context.Context, id string) error {
	ok, err := s.core.priceListExists(ctx, s.pool, id)
	if err != nil {
		return err
	}
	if !ok {
		return fieldErr("priceListId", "not_found", "price list does not exist")
	}
	return nil
}

func (s *Server) ListTenants(ctx context.Context, req coreapi.ListTenantsRequestObject) (coreapi.ListTenantsResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	f := tenant.Filter{Search: strOrEmpty(p.Q)}
	if p.Status != nil {
		f.Status = tenant.Status(*p.Status)
	}
	if p.KycStatus != nil {
		f.KYCStatus = tenant.KYCStatus(*p.KycStatus)
	}
	mobile := ""
	if f.Search != "" {
		if m, err := msisdn.Normalize(f.Search); err == nil {
			mobile = m
		}
	}
	items, next, err := s.core.tenants.List(ctx, s.pool, f, mobile, pageLimit(p.Limit), after)
	if err != nil {
		return nil, tenantError(err)
	}
	out := coreapi.ListTenants200JSONResponse{Items: make([]coreapi.Tenant, len(items)), NextCursor: nullCursor(next)}
	for i, r := range items {
		out.Items[i] = tenantView(r)
	}
	return out, nil
}

func (s *Server) CreateTenant(ctx context.Context, req coreapi.CreateTenantRequestObject) (coreapi.CreateTenantResponseObject, error) {
	b := req.Body
	mobile, err := normalizeMobileField("contactMobile", b.ContactMobile)
	if err != nil {
		return nil, err
	}
	in := tenant.CreateInput{
		Name: b.Name, Type: tenant.Type(b.Type), NationalID: strOrEmpty(b.NationalId), ContactName: strOrEmpty(b.ContactName),
		ContactMobile: mobile, DailyMessageLimit: b.DailyMessageLimit, MaxTPS: b.MaxTps, Note: strOrEmpty(b.Note),
		CreatedBy: ctxAdminID(ctx),
	}
	if b.ContactEmail != nil {
		in.ContactEmail = string(*b.ContactEmail)
	}
	if b.RefundUndelivered != nil {
		in.RefundUndelivered = *b.RefundUndelivered
	}
	if b.PriceListId != nil {
		in.PriceListID = b.PriceListId.String()
		if err := s.checkPriceList(ctx, in.PriceListID); err != nil {
			return nil, err
		}
	}
	r, err := s.core.tenants.Create(ctx, in)
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.CreateTenant201JSONResponse(tenantView(r)), nil
}

func (s *Server) GetTenant(ctx context.Context, req coreapi.GetTenantRequestObject) (coreapi.GetTenantResponseObject, error) {
	r, err := s.core.tenants.GetRecord(ctx, s.pool, req.TenantId.String())
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.GetTenant200JSONResponse(tenantView(r)), nil
}

// optional converts a generated nullable field.
func optional[T any](n nullable.Nullable[T]) tenant.Optional[T] {
	if !n.IsSpecified() {
		return tenant.Optional[T]{}
	}
	if n.IsNull() {
		return tenant.Optional[T]{Set: true, Null: true}
	}
	v, _ := n.Get()
	return tenant.Optional[T]{Set: true, Value: v}
}

func optPtr[T any](p *T) tenant.Optional[T] {
	if p == nil {
		return tenant.Optional[T]{}
	}
	return tenant.Optional[T]{Set: true, Value: *p}
}

func (s *Server) UpdateTenant(ctx context.Context, req coreapi.UpdateTenantRequestObject) (coreapi.UpdateTenantResponseObject, error) {
	b := req.Body
	p := tenant.Patch{
		Name: optPtr(b.Name), NationalID: optional(b.NationalId), ContactName: optional(b.ContactName),
		DailyMessageLimit: optional(b.DailyMessageLimit), MaxTPS: optional(b.MaxTps),
		RefundUndelivered: optPtr(b.RefundUndelivered), Note: optional(b.Note),
	}
	if b.ContactMobile != nil {
		m, err := normalizeMobileField("contactMobile", *b.ContactMobile)
		if err != nil {
			return nil, err
		}
		p.ContactMobile = tenant.Optional[string]{Set: true, Value: m}
	}
	if e := optional(b.ContactEmail); e.Set {
		p.ContactEmail = tenant.Optional[string]{Set: true, Null: e.Null, Value: string(e.Value)}
	}
	if pl := optional(b.PriceListId); pl.Set {
		p.PriceListID = tenant.Optional[string]{Set: true, Null: pl.Null}
		if !pl.Null {
			p.PriceListID.Value = pl.Value.String()
			if err := s.checkPriceList(ctx, p.PriceListID.Value); err != nil {
				return nil, err
			}
		}
	}
	r, err := s.core.tenants.Update(ctx, req.TenantId.String(), p)
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.UpdateTenant200JSONResponse(tenantView(r)), nil
}

func (s *Server) SetTenantStatus(ctx context.Context, req coreapi.SetTenantStatusRequestObject) (coreapi.SetTenantStatusResponseObject, error) {
	r, err := s.core.tenants.SetStatus(ctx, req.TenantId.String(), tenant.Status(req.Body.Status), req.Body.Reason)
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.SetTenantStatus200JSONResponse(tenantView(r)), nil
}

// ---------------------------------------------------------------- KYC

func kycView(d tenant.Document) coreapi.KycDocument {
	return coreapi.KycDocument{
		Id: mustUUID(d.ID), TenantId: mustUUID(d.TenantID), Type: coreapi.KycDocumentType(d.Type), FileName: d.FileName,
		ContentType: coreapi.KycDocumentContentType(d.ContentType), Size: d.Size, Sha256: d.SHA256,
		Note: nullString(d.Note), UploadedBy: mustUUID(d.UploadedBy), CreatedAt: d.CreatedAt,
	}
}

func (s *Server) ListKycDocuments(ctx context.Context, req coreapi.ListKycDocumentsRequestObject) (coreapi.ListKycDocumentsResponseObject, error) {
	docs, err := s.core.tenants.ListDocuments(ctx, s.pool, req.TenantId.String())
	if err != nil {
		return nil, tenantError(err)
	}
	out := coreapi.ListKycDocuments200JSONResponse{Items: make([]coreapi.KycDocument, len(docs)), NextCursor: nullCursor("")}
	for i, d := range docs {
		out.Items[i] = kycView(d)
	}
	return out, nil
}

// upload is a received file.
type upload struct {
	fileName    string
	contentType string
	data        []byte
	sha256      string
}

func fileTooLarge() *httpx.Error {
	return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "file_too_large", Title: "File too large",
		Detail: "files may be at most 10 MiB"}
}

var allowedUploadTypes = map[string]bool{"image/jpeg": true, "image/png": true, "application/pdf": true}

// readUpload reads a multipart body: the "file" part and the named text
// fields (values at most 4 KiB). The content type is sniffed from the
// bytes, never taken from the client.
func readUpload(mr *multipart.Reader, fields map[string]*string) (*upload, error) {
	if mr == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Expected multipart/form-data")
	}
	var up *upload
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, uploadReadErr(err)
		}
		name := part.FormName()
		switch {
		case name == "file":
			data, err := io.ReadAll(io.LimitReader(part, maxUploadFile+1))
			if err != nil {
				return nil, uploadReadErr(err)
			}
			if len(data) > maxUploadFile {
				return nil, fileTooLarge()
			}
			if len(data) == 0 {
				return nil, fieldErr("file", "required", "is empty")
			}
			ct := http.DetectContentType(data)
			if i := strings.IndexByte(ct, ';'); i >= 0 {
				ct = ct[:i]
			}
			if !allowedUploadTypes[ct] {
				return nil, httpx.Unprocessable("unsupported_file_type", "Only JPEG, PNG or PDF files are accepted")
			}
			sum := sha256.Sum256(data)
			up = &upload{fileName: cleanFileName(part.FileName(), ct), contentType: ct, data: data, sha256: hex.EncodeToString(sum[:])}
		case fields[name] != nil:
			v, err := io.ReadAll(io.LimitReader(part, 4097))
			if err != nil {
				return nil, uploadReadErr(err)
			}
			if len(v) > 4096 {
				return nil, fieldErr(name, "too_long", "is too long")
			}
			*fields[name] = string(v)
		default:
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Unknown form field")
		}
		_ = part.Close()
	}
	if up == nil {
		return nil, fieldErr("file", "required", "is required")
	}
	return up, nil
}

func uploadReadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return fileTooLarge()
	}
	return httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
}

// cleanFileName keeps a safe display name.
func cleanFileName(name, ct string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	if len(name) > 200 {
		name = name[:200]
	}
	if name == "" || name == "." {
		ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "application/pdf": ".pdf"}[ct]
		name = "file" + ext
	}
	return name
}

var kycTypes = map[string]bool{"national_card": true, "birth_certificate": true, "official_gazette": true,
	"company_registration": true, "business_license": true, "other": true}

func (s *Server) UploadKycDocument(ctx context.Context, req coreapi.UploadKycDocumentRequestObject) (coreapi.UploadKycDocumentResponseObject, error) {
	var typ, note string
	up, err := readUpload(req.Body, map[string]*string{"type": &typ, "note": &note})
	if err != nil {
		return nil, err
	}
	if !kycTypes[typ] {
		return nil, fieldErr("type", "invalid_value", "is not an allowed value")
	}
	if len([]rune(note)) > 1000 {
		return nil, fieldErr("note", "too_long", "is too long")
	}
	d, err := s.core.tenants.UploadDocument(ctx, req.TenantId.String(), tenant.UploadInput{
		Type: tenant.DocumentType(typ), FileName: up.fileName, ContentType: up.contentType, Content: up.data,
		SHA256: up.sha256, Note: strings.TrimSpace(note), UploadedBy: ctxAdminID(ctx),
	})
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.UploadKycDocument201JSONResponse(kycView(d)), nil
}

func contentDisposition(kind, name string) *string {
	v := mime.FormatMediaType(kind, map[string]string{"filename": name})
	if v == "" {
		v = kind
	}
	return &v
}

func (s *Server) DownloadKycDocument(ctx context.Context, req coreapi.DownloadKycDocumentRequestObject) (coreapi.DownloadKycDocumentResponseObject, error) {
	d, data, err := s.core.tenants.DocumentContent(ctx, req.TenantId.String(), req.DocumentId.String())
	if err != nil {
		return nil, tenantError(err)
	}
	h := coreapi.DownloadKycDocument200ResponseHeaders{ContentDisposition: contentDisposition("attachment", d.FileName)}
	body, n := bytes.NewReader(data), int64(len(data))
	switch d.ContentType {
	case "application/pdf":
		return coreapi.DownloadKycDocument200ApplicationpdfResponse{Body: body, ContentLength: n, Headers: h}, nil
	case "image/png":
		return coreapi.DownloadKycDocument200ImagepngResponse{Body: body, ContentLength: n, Headers: h}, nil
	default:
		return coreapi.DownloadKycDocument200ImagejpegResponse{Body: body, ContentLength: n, Headers: h}, nil
	}
}

func (s *Server) DeleteKycDocument(ctx context.Context, req coreapi.DeleteKycDocumentRequestObject) (coreapi.DeleteKycDocumentResponseObject, error) {
	if err := s.core.tenants.DeleteDocument(ctx, req.TenantId.String(), req.DocumentId.String()); err != nil {
		return nil, tenantError(err)
	}
	return coreapi.DeleteKycDocument204Response{}, nil
}

func (s *Server) ReviewTenantKyc(ctx context.Context, req coreapi.ReviewTenantKycRequestObject) (coreapi.ReviewTenantKycResponseObject, error) {
	r, err := s.core.tenants.ReviewKYC(ctx, req.TenantId.String(), req.Body.Decision == coreapi.DecisionApprove,
		strOrEmpty(req.Body.Note), ctxAdminID(ctx))
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.ReviewTenantKyc200JSONResponse(tenantView(r)), nil
}

// ---------------------------------------------------------------- API keys

func apiKeyView(k tenant.APIKey) coreapi.ApiKey {
	out := coreapi.ApiKey{
		Id: mustUUID(k.ID), TenantId: mustUUID(k.TenantID), Name: k.Name, Prefix: k.Prefix, Live: k.Live,
		Scopes: make([]coreapi.ApiScope, len(k.Scopes)), AllowedIps: make([]string, len(k.AllowedIPs)),
		LastUsedAt: nullTime(k.LastUsedAt), ExpiresAt: nullTime(k.ExpiresAt), RevokedAt: nullTime(k.RevokedAt),
		CreatedAt: k.CreatedAt,
	}
	for i, sc := range k.Scopes {
		out.Scopes[i] = coreapi.ApiScope(sc)
	}
	for i, p := range k.AllowedIPs {
		if p.IsSingleIP() {
			out.AllowedIps[i] = p.Addr().String()
		} else {
			out.AllowedIps[i] = p.String()
		}
	}
	return out
}

func scopesIn(in []coreapi.ApiScope) []tenant.Scope {
	out := make([]tenant.Scope, len(in))
	for i, s := range in {
		out[i] = tenant.Scope(s)
	}
	return out
}

func (s *Server) ListApiKeys(ctx context.Context, req coreapi.ListApiKeysRequestObject) (coreapi.ListApiKeysResponseObject, error) {
	keys, err := s.core.tenants.ListAPIKeys(ctx, s.pool, req.TenantId.String())
	if err != nil {
		return nil, tenantError(err)
	}
	out := coreapi.ListApiKeys200JSONResponse{Items: make([]coreapi.ApiKey, len(keys)), NextCursor: nullCursor("")}
	for i, k := range keys {
		out.Items[i] = apiKeyView(k)
	}
	return out, nil
}

func (s *Server) CreateApiKey(ctx context.Context, req coreapi.CreateApiKeyRequestObject) (coreapi.CreateApiKeyResponseObject, error) {
	b := req.Body
	in := tenant.APIKeyInput{Name: b.Name, Scopes: scopesIn(b.Scopes), Live: true, CreatedBy: ctxAdminID(ctx)}
	if b.Live != nil {
		in.Live = *b.Live
	}
	if b.AllowedIps != nil {
		ips, idx, err := tenant.ParseAllowedIPs(*b.AllowedIps)
		if err != nil {
			return nil, fieldErr("allowedIps."+itoa(idx), "invalid_value", "is not an IP address or CIDR")
		}
		in.AllowedIPs = ips
	}
	if b.ExpiresAt != nil {
		if !b.ExpiresAt.After(s.now()) {
			return nil, fieldErr("expiresAt", "invalid_value", "must be in the future")
		}
		in.ExpiresAt = *b.ExpiresAt
	}
	k, secret, err := s.core.tenants.CreateAPIKey(ctx, req.TenantId.String(), in)
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.CreateApiKey201JSONResponse{ApiKey: apiKeyView(k), Secret: secret}, nil
}

func (s *Server) UpdateApiKey(ctx context.Context, req coreapi.UpdateApiKeyRequestObject) (coreapi.UpdateApiKeyResponseObject, error) {
	b := req.Body
	p := tenant.APIKeyPatch{Name: b.Name}
	if b.Scopes != nil {
		p.Scopes = scopesIn(*b.Scopes)
	}
	if b.AllowedIps != nil {
		ips, idx, err := tenant.ParseAllowedIPs(*b.AllowedIps)
		if err != nil {
			return nil, fieldErr("allowedIps."+itoa(idx), "invalid_value", "is not an IP address or CIDR")
		}
		p.AllowedIPs = ips
	}
	if e := optional(b.ExpiresAt); e.Set {
		p.ExpiresAt = tenant.Optional[time.Time]{Set: true, Null: e.Null, Value: e.Value}
	}
	k, err := s.core.tenants.UpdateAPIKey(ctx, req.ApiKeyId.String(), p)
	if err != nil {
		return nil, tenantError(err)
	}
	return coreapi.UpdateApiKey200JSONResponse(apiKeyView(k)), nil
}

func (s *Server) RevokeApiKey(ctx context.Context, req coreapi.RevokeApiKeyRequestObject) (coreapi.RevokeApiKeyResponseObject, error) {
	if err := s.core.tenants.RevokeAPIKey(ctx, req.ApiKeyId.String()); err != nil {
		return nil, tenantError(err)
	}
	return coreapi.RevokeApiKey204Response{}, nil
}
