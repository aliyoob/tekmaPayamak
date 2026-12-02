package kyc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/tenant"
)

// documentTypes are the accepted document files (the tenant_kyc_documents
// constraint): JPEG, PNG and PDF.
var documentTypes = map[string]bool{"image/jpeg": true, "image/png": true, "application/pdf": true}

// sniff returns the content type of content detected from its bytes (the
// client's header is never trusted), or ErrUnsupportedFile.
func sniff(content []byte, allowed map[string]bool) (string, error) {
	if len(content) == 0 {
		return "", ErrUnsupportedFile
	}
	if len(content) > MaxFileSize {
		return "", ErrFileTooLarge
	}
	ct := http.DetectContentType(content)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	// DetectContentType knows WebM as video/webm and ISO BMFF with an mp4
	// brand as video/mp4; also accept the common "isom"/"mp42" brands it
	// reports as application/octet-stream.
	if ct == "application/octet-stream" && len(content) >= 12 && bytes.Equal(content[4:8], []byte("ftyp")) {
		ct = "video/mp4"
	}
	if !allowed[ct] {
		return "", ErrUnsupportedFile
	}
	return ct, nil
}

// SniffDocument returns the content type of a document file (JPEG, PNG or
// PDF), or ErrUnsupportedFile / ErrFileTooLarge.
func SniffDocument(content []byte) (string, error) { return sniff(content, documentTypes) }

// CleanFileName keeps the base name of an uploaded file, without control
// characters, at most 150 characters ("file" when nothing is left).
func CleanFileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	for utf8.RuneCountInString(name) > 150 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

func toDocument(d tenant.KYCDocument) Document {
	return Document{ID: d.ID, Type: string(d.Type), FileName: d.FileName, ContentType: d.ContentType, Size: d.Size,
		Status: d.Status, Reason: Reason(d.Reason), CreatedAt: d.CreatedAt}
}

// ListDocuments returns the account's documents, newest first.
func (s *Service) ListDocuments(ctx context.Context, tenantID string) ([]Document, error) {
	docs, err := tenant.ListKYCDocuments(ctx, s.db, tenantID, s.opts.MaxDocuments*2)
	if err != nil {
		return nil, mapTenantErr(err)
	}
	out := make([]Document, len(docs))
	for i, d := range docs {
		out[i] = toDocument(d)
	}
	return out, nil
}

// UploadDocument stores a document (JPEG, PNG or PDF, at most 10 MiB) as
// pending. It does not change the KYC status: the customer submits the
// case for review (SubmitReview).
func (s *Service) UploadDocument(ctx context.Context, tenantID, userID, docType string, f File) (Document, error) {
	if !slices.Contains(UploadableDocumentTypes, docType) {
		return Document{}, ErrInvalidDecision
	}
	ct, err := SniffDocument(f.Content)
	if err != nil {
		return Document{}, err
	}
	sum := sha256.Sum256(f.Content)
	now := s.now()
	var out Document
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, tenantID)
		if err != nil {
			return mapTenantErr(err)
		}
		if t.KYCLevel >= 2 {
			return ErrAlreadyVerified
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenant_kyc_documents WHERE tenant_id = $1`, t.ID).Scan(&n); err != nil {
			return err
		}
		if n >= s.opts.MaxDocuments {
			return ErrTooManyDocuments
		}
		d, err := tenant.InsertKYCDocument(ctx, tx, t.ID, tenant.UploadInput{Type: tenant.DocumentType(docType),
			FileName: CleanFileName(f.Name), ContentType: ct, Content: f.Content, SHA256: hex.EncodeToString(sum[:]),
			UploadedBy: userID}, now)
		if err != nil {
			return err
		}
		out = toDocument(d)
		return record(ctx, tx, now, t.ID, "kyc.document_upload", nil, map[string]any{"documentId": d.ID, "type": docType,
			"fileName": d.FileName, "size": d.Size, "contentType": ct})
	})
	return out, err
}

// DeleteDocument removes a document that is neither accepted nor part of
// a case under review (ErrDocumentLocked).
func (s *Service) DeleteDocument(ctx context.Context, tenantID, docID string) error {
	now := s.now()
	return db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, tenantID)
		if err != nil {
			return mapTenantErr(err)
		}
		d, err := tenant.GetKYCDocument(ctx, tx, t.ID, docID, true)
		if errors.Is(err, tenant.ErrDocumentNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		p, err := loadProfile(ctx, tx, t.ID, false)
		if err != nil {
			return err
		}
		if d.Status == tenant.DocumentAccepted || !p.ReviewRequestedAt.IsZero() {
			return ErrDocumentLocked
		}
		if _, err := tenant.DeleteKYCDocumentTx(ctx, tx, t.ID, docID); err != nil {
			return err
		}
		return record(ctx, tx, now, t.ID, "kyc.document_delete", map[string]any{"documentId": d.ID, "type": d.Type,
			"fileName": d.FileName}, nil)
	})
}
