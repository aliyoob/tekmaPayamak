package supportadmin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/support"
	"tekmapayamak/internal/support/supportadmin/supportadmingen"
)

const (
	// maxJSONBody bounds JSON request bodies.
	maxJSONBody = 1 << 20
	// maxUploadBody bounds the attachment upload (file + multipart framing).
	maxUploadBody = support.MaxAttachment + 1<<20
)

// Server implements supportadmingen.StrictServerInterface.
type Server struct {
	Tickets  *support.Service
	Requests *lines.RequestService
	Log      *slog.Logger
}

var _ supportadmingen.StrictServerInterface = (*Server)(nil)

// Mount registers the routes on r (inside the authenticated /admin/v1
// group). Every operation is authorized by OperationPermissions.
func (s *Server) Mount(r chi.Router) {
	reqErr := httpx.RequestErrorHandler(s.Log, maxUploadBody)
	strict := supportadmingen.NewStrictHandlerWithOptions(s, []supportadmingen.StrictMiddlewareFunc{authorize},
		supportadmingen.StrictHTTPServerOptions{RequestErrorHandlerFunc: reqErr, ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(s.Log)})
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				limit := int64(maxJSONBody)
				if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/support/attachments") {
					limit = maxUploadBody
				}
				req.Body = http.MaxBytesReader(w, req.Body, limit)
				next.ServeHTTP(w, req)
			})
		})
		supportadmingen.HandlerWithOptions(strict, supportadmingen.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: reqErr})
	})
}

// authorize enforces OperationPermissions (401 without an admin, 403
// forbidden naming the permission).
func authorize(f supportadmingen.StrictHandlerFunc, op string) supportadmingen.StrictHandlerFunc {
	perm, known := OperationPermissions[op]
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		admin, ok := iam.AdminFrom(ctx)
		if !ok {
			return nil, httpx.Unauthorized()
		}
		if !known || !admin.Has(perm) {
			e := httpx.Forbidden()
			if known {
				e.Detail = "missing permission " + string(perm)
			}
			return nil, e
		}
		return f(ctx, w, r, req)
	}
}

func staff(ctx context.Context) support.Actor {
	a, _ := iam.AdminFrom(ctx)
	return support.Actor{Author: support.AuthorStaff, ID: a.ID, Name: a.Name}
}

func validation(field, code, msg string) *httpx.Error {
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Title: "Validation failed",
		Fields: []httpx.FieldError{{Field: field, Code: code, Message: msg}}}
}

// mapErr turns domain errors into problems.
func mapErr(err error, what string) error {
	var (
		he  *httpx.Error
		sie *support.InputError
		lie *lines.RequestInputError
	)
	switch {
	case errors.As(err, &he):
		return he
	case errors.Is(err, support.ErrNotFound), errors.Is(err, lines.ErrRequestNotFound):
		return httpx.NotFound(what)
	case errors.Is(err, support.ErrInvalidCursor), errors.Is(err, lines.ErrInvalidInput):
		return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	case errors.Is(err, support.ErrUnsupportedFile):
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "unsupported_file", Title: "Only JPEG, PNG or PDF files"}
	case errors.Is(err, support.ErrFileTooLarge):
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Title: "File too large"}
	case errors.Is(err, lines.ErrRequestClosed):
		return httpx.Conflict("request_closed", "The line request is closed")
	case errors.As(err, &sie):
		return validation(sie.Field, sie.Code, sie.Message)
	case errors.As(err, &lie):
		if lie.Code == "note_required" {
			e := validation(lie.Field, lie.Code, lie.Message)
			e.Code, e.Title = "note_required", "A note is required"
			return e
		}
		return validation(lie.Field, lie.Code, lie.Message)
	}
	return err
}

func limitOf(l *int) int {
	if l == nil {
		return 50
	}
	return *l
}

func nullStr(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

func nullUUID(s string) nullable.Nullable[uuid.UUID] {
	u, err := uuid.Parse(s)
	if err != nil {
		return nullable.NewNullNullable[uuid.UUID]()
	}
	return nullable.NewNullableWithValue(u)
}

// ---------------------------------------------------------------- tickets

func toTicket(t support.Ticket) supportadmingen.Ticket {
	return supportadmingen.Ticket{Id: uuid.MustParse(t.ID), Number: t.Number, TenantId: uuid.MustParse(t.TenantID),
		Subject: t.Subject, Category: supportadmingen.TicketCategory(t.Category), Status: supportadmingen.TicketStatus(t.Status),
		CreatedAt: t.CreatedAt, LastMessageAt: t.LastMessageAt}
}

func toFile(a support.Attachment) supportadmingen.StoredFile {
	return supportadmingen.StoredFile{Id: uuid.MustParse(a.ID), FileName: a.FileName,
		ContentType: supportadmingen.StoredFileContentType(a.ContentType), Size: a.Size, CreatedAt: a.CreatedAt}
}

func toDetail(d support.Detail) supportadmingen.TicketDetail {
	t := toTicket(d.Ticket)
	out := supportadmingen.TicketDetail{Id: t.Id, Number: t.Number, TenantId: t.TenantId, Subject: t.Subject, Category: t.Category,
		Status: t.Status, CreatedAt: t.CreatedAt, LastMessageAt: t.LastMessageAt,
		Messages: make([]supportadmingen.TicketMessage, len(d.Messages))}
	for i, m := range d.Messages {
		files := make([]supportadmingen.StoredFile, len(m.Attachments))
		for j, a := range m.Attachments {
			files[j] = toFile(a)
		}
		out.Messages[i] = supportadmingen.TicketMessage{Id: uuid.MustParse(m.ID), Author: supportadmingen.TicketMessageAuthor(m.Author),
			AuthorId: nullUUID(m.AuthorID), AuthorName: m.AuthorName, Body: m.Body, Attachments: files, CreatedAt: m.CreatedAt}
	}
	return out
}

// ListSupportTickets implements supportadmingen.StrictServerInterface.
func (s *Server) ListSupportTickets(ctx context.Context, req supportadmingen.ListSupportTicketsRequestObject) (supportadmingen.ListSupportTicketsResponseObject, error) {
	p := req.Params
	f := support.Filter{}
	if p.TenantId != nil {
		f.TenantID = p.TenantId.String()
	}
	if p.Status != nil {
		if f.Status = support.Status(*p.Status); !f.Status.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid status")
		}
	}
	if p.Category != nil {
		if f.Category = support.Category(*p.Category); !f.Category.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid category")
		}
	}
	limit := limitOf(p.Limit)
	if limit < 1 || limit > 200 {
		return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "limit must be between 1 and 200")
	}
	cursor := ""
	if p.Cursor != nil {
		cursor = *p.Cursor
	}
	items, next, err := s.Tickets.AdminList(ctx, f, limit, cursor)
	if err != nil {
		return nil, mapErr(err, "ticket")
	}
	out := supportadmingen.TicketPage{Items: make([]supportadmingen.Ticket, len(items)), NextCursor: nullStr(next)}
	for i, t := range items {
		out.Items[i] = toTicket(t)
	}
	return supportadmingen.ListSupportTickets200JSONResponse(out), nil
}

// GetSupportTicket implements supportadmingen.StrictServerInterface.
func (s *Server) GetSupportTicket(ctx context.Context, req supportadmingen.GetSupportTicketRequestObject) (supportadmingen.GetSupportTicketResponseObject, error) {
	d, err := s.Tickets.AdminGet(ctx, req.TicketId.String())
	if err != nil {
		return nil, mapErr(err, "ticket")
	}
	return supportadmingen.GetSupportTicket200JSONResponse(toDetail(d)), nil
}

// ReplySupportTicket implements supportadmingen.StrictServerInterface.
func (s *Server) ReplySupportTicket(ctx context.Context, req supportadmingen.ReplySupportTicketRequestObject) (supportadmingen.ReplySupportTicketResponseObject, error) {
	if req.Body == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	var att []string
	if req.Body.AttachmentIds != nil {
		for _, id := range *req.Body.AttachmentIds {
			att = append(att, id.String())
		}
	}
	d, err := s.Tickets.AdminReply(ctx, staff(ctx), req.TicketId.String(), req.Body.Body, att)
	if err != nil {
		return nil, mapErr(err, "ticket or attachment")
	}
	return supportadmingen.ReplySupportTicket201JSONResponse(toDetail(d)), nil
}

// SetSupportTicketStatus implements supportadmingen.StrictServerInterface.
func (s *Server) SetSupportTicketStatus(ctx context.Context, req supportadmingen.SetSupportTicketStatusRequestObject) (supportadmingen.SetSupportTicketStatusResponseObject, error) {
	if req.Body == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	d, err := s.Tickets.AdminSetStatus(ctx, req.TicketId.String(), support.Status(req.Body.Status))
	if err != nil {
		return nil, mapErr(err, "ticket")
	}
	return supportadmingen.SetSupportTicketStatus200JSONResponse(toDetail(d)), nil
}

// UploadSupportAttachment implements supportadmingen.StrictServerInterface.
func (s *Server) UploadSupportAttachment(ctx context.Context, req supportadmingen.UploadSupportAttachmentRequestObject) (supportadmingen.UploadSupportAttachmentResponseObject, error) {
	name, data, err := ReadFilePart(req.Body, support.MaxAttachment)
	if err != nil {
		return nil, mapErr(err, "file")
	}
	a, err := s.Tickets.Upload(ctx, staff(ctx), name, data)
	if err != nil {
		return nil, mapErr(err, "file")
	}
	return supportadmingen.UploadSupportAttachment201JSONResponse(toFile(a)), nil
}

// DownloadSupportAttachment implements supportadmingen.StrictServerInterface.
func (s *Server) DownloadSupportAttachment(ctx context.Context, req supportadmingen.DownloadSupportAttachmentRequestObject) (supportadmingen.DownloadSupportAttachmentResponseObject, error) {
	a, data, err := s.Tickets.AdminDownload(ctx, req.AttachmentId.String())
	if err != nil {
		return nil, mapErr(err, "attachment")
	}
	return FileResponse{Name: a.FileName, ContentType: a.ContentType, Data: data}, nil
}

// FileResponse sends a stored file as a download with its own type.
type FileResponse struct {
	Name        string
	ContentType string
	Data        []byte
}

// VisitDownloadSupportAttachmentResponse implements the generated
// response interface.
func (f FileResponse) VisitDownloadSupportAttachmentResponse(w http.ResponseWriter) error {
	WriteFile(w, f.Name, f.ContentType, f.Data)
	return nil
}

// WriteFile writes data as an attachment download that browsers never
// render inline or sniff into another type.
func WriteFile(w http.ResponseWriter, name, contentType string, data []byte) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// ErrNoFile: the multipart body has no part named file.
var ErrNoFile = errors.New("supportadmin: no file part")

// ReadFilePart reads the part named "file" of a multipart body (at most
// max bytes, support.ErrFileTooLarge beyond).
func ReadFilePart(mr *multipart.Reader, max int64) (string, []byte, error) {
	if mr == nil {
		return "", nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Expected a multipart/form-data body")
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return "", nil, validation("file", "required", "send the file in a part named file")
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return "", nil, support.ErrFileTooLarge
			}
			return "", nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		var buf bytes.Buffer
		n, err := io.Copy(&buf, io.LimitReader(part, max+1))
		_ = part.Close()
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return "", nil, support.ErrFileTooLarge
			}
			return "", nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
		}
		if n > max {
			return "", nil, support.ErrFileTooLarge
		}
		return part.FileName(), buf.Bytes(), nil
	}
}

// ------------------------------------------------------------ line requests

func toRequest(r lines.Request) supportadmingen.LineRequest {
	cl := make([]supportadmingen.LineRequestChecklistItem, len(r.Checklist))
	for i, it := range r.Checklist {
		cl[i] = supportadmingen.LineRequestChecklistItem{Key: supportadmingen.ChecklistKey(it.Key), Done: it.Done}
	}
	return supportadmingen.LineRequest{Id: uuid.MustParse(r.ID), TenantId: uuid.MustParse(r.TenantID),
		Kind: supportadmingen.LineRequestKind(r.Kind), Prefix: nullStr(r.Prefix), PreferredNumber: nullStr(r.PreferredNumber),
		LineId: nullUUID(r.LineID), Note: nullStr(r.Note), Status: supportadmingen.LineRequestStatus(r.Status),
		AdminNote: nullStr(r.AdminNote), Checklist: cl, CreatedBy: nullUUID(r.CreatedBy), CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt}
}

// ListLineRequests implements supportadmingen.StrictServerInterface.
func (s *Server) ListLineRequests(ctx context.Context, req supportadmingen.ListLineRequestsRequestObject) (supportadmingen.ListLineRequestsResponseObject, error) {
	p := req.Params
	f := lines.RequestFilter{}
	if p.TenantId != nil {
		f.TenantID = p.TenantId.String()
	}
	if p.Status != nil {
		if f.Status = lines.RequestStatus(*p.Status); !f.Status.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid status")
		}
	}
	if p.Kind != nil {
		f.Kind = lines.RequestKind(*p.Kind)
		if f.Kind != lines.RequestDedicated && f.Kind != lines.RequestServiceConversion {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid kind")
		}
	}
	if p.Open != nil {
		f.Open = *p.Open
	}
	limit := limitOf(p.Limit)
	if limit < 1 || limit > 200 {
		return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "limit must be between 1 and 200")
	}
	cursor := ""
	if p.Cursor != nil {
		cursor = *p.Cursor
	}
	items, next, err := s.Requests.AdminList(ctx, f, limit, cursor)
	if err != nil {
		return nil, mapErr(err, "line request")
	}
	out := supportadmingen.LineRequestPage{Items: make([]supportadmingen.LineRequest, len(items)), NextCursor: nullStr(next)}
	for i, r := range items {
		out.Items[i] = toRequest(r)
	}
	return supportadmingen.ListLineRequests200JSONResponse(out), nil
}

// GetLineRequest implements supportadmingen.StrictServerInterface.
func (s *Server) GetLineRequest(ctx context.Context, req supportadmingen.GetLineRequestRequestObject) (supportadmingen.GetLineRequestResponseObject, error) {
	r, err := s.Requests.AdminGet(ctx, req.LineRequestId.String())
	if err != nil {
		return nil, mapErr(err, "line request")
	}
	return supportadmingen.GetLineRequest200JSONResponse(toRequest(r)), nil
}

// UpdateLineRequest implements supportadmingen.StrictServerInterface.
func (s *Server) UpdateLineRequest(ctx context.Context, req supportadmingen.UpdateLineRequestRequestObject) (supportadmingen.UpdateLineRequestResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	var p lines.RequestPatch
	if b.Status != nil {
		st := lines.RequestStatus(*b.Status)
		p.Status = &st
	}
	if b.Checklist != nil {
		cl := make([]lines.ChecklistItem, len(*b.Checklist))
		for i, it := range *b.Checklist {
			cl[i] = lines.ChecklistItem{Key: string(it.Key), Done: it.Done}
		}
		p.Checklist = &cl
	}
	if b.AdminNote.IsSpecified() {
		note := ""
		if !b.AdminNote.IsNull() {
			note = b.AdminNote.MustGet()
		}
		p.AdminNote = &note
	}
	r, err := s.Requests.AdminUpdate(ctx, req.LineRequestId.String(), p)
	if err != nil {
		return nil, mapErr(err, "line request")
	}
	return supportadmingen.UpdateLineRequest200JSONResponse(toRequest(r)), nil
}
