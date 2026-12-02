package portalapi

import (
	"context"
	"mime"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/support"
)

// msgCustomer is the support actor of the session's user.
func msgCustomer(p *customers.Principal) support.Actor {
	return support.Actor{Author: support.AuthorCustomer, ID: p.UserID, Name: p.UserName, TenantID: p.TenantID}
}

func msgToTicket(t support.Ticket) portalgen.Ticket {
	return portalgen.Ticket{Id: uuid.MustParse(t.ID), Number: int(t.Number), Subject: t.Subject,
		Category: portalgen.TicketCategory(t.Category), Status: portalgen.TicketStatus(t.Status),
		CreatedAt: t.CreatedAt.UTC(), LastMessageAt: t.LastMessageAt.UTC()}
}

func msgToStoredFile(a support.Attachment) portalgen.StoredFile {
	return portalgen.StoredFile{Id: uuid.MustParse(a.ID), FileName: a.FileName,
		ContentType: portalgen.StoredFileContentType(a.ContentType), Size: a.Size, CreatedAt: a.CreatedAt.UTC()}
}

// msgToTicketDetail shows staff authors as support.StaffDisplayName (the
// customer never sees which admin answered).
func msgToTicketDetail(d support.Detail) portalgen.TicketDetail {
	t := msgToTicket(d.Ticket)
	out := portalgen.TicketDetail{Id: t.Id, Number: t.Number, Subject: t.Subject, Category: t.Category, Status: t.Status,
		CreatedAt: t.CreatedAt, LastMessageAt: t.LastMessageAt, Messages: make([]portalgen.TicketMessage, len(d.Messages))}
	for i, m := range d.Messages {
		name := m.AuthorName
		if m.Author == support.AuthorStaff {
			name = support.StaffDisplayName
		}
		files := make([]portalgen.StoredFile, len(m.Attachments))
		for j, a := range m.Attachments {
			files[j] = msgToStoredFile(a)
		}
		out.Messages[i] = portalgen.TicketMessage{Id: uuid.MustParse(m.ID), Author: portalgen.TicketMessageAuthor(m.Author),
			AuthorName: name, Body: m.Body, Attachments: files, CreatedAt: m.CreatedAt.UTC()}
	}
	return out
}

// ListTickets implements portalgen.StrictServerInterface.
func (s *Server) ListTickets(ctx context.Context, req portalgen.ListTicketsRequestObject) (portalgen.ListTicketsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	var status support.Status
	if q.Status != nil {
		status = support.Status(*q.Status)
	}
	items, next, err := s.msg.tickets.List(ctx, tid, status, pageLimit(q.Limit), cursor)
	if err != nil {
		return nil, msgErr(ctx, err, "ticket")
	}
	out := portalgen.TicketPage{Items: make([]portalgen.Ticket, len(items)), NextCursor: msgNullString(strOrEmpty(encodeCursor(next)))}
	for i, t := range items {
		out.Items[i] = msgToTicket(t)
	}
	return portalgen.ListTickets200JSONResponse(out), nil
}

// CreateTicket implements portalgen.StrictServerInterface.
func (s *Server) CreateTicket(ctx context.Context, req portalgen.CreateTicketRequestObject) (portalgen.CreateTicketResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	d, err := s.msg.tickets.Create(ctx, msgCustomer(p), support.CreateInput{Subject: b.Subject,
		Category: support.Category(b.Category), Body: b.Body, AttachmentIDs: msgIDs(b.AttachmentIds)})
	if err != nil {
		return nil, msgErr(ctx, err, "attachment")
	}
	return portalgen.CreateTicket201JSONResponse(msgToTicketDetail(d)), nil
}

// GetTicket implements portalgen.StrictServerInterface.
func (s *Server) GetTicket(ctx context.Context, req portalgen.GetTicketRequestObject) (portalgen.GetTicketResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.msg.tickets.Get(ctx, tid, req.TicketId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "ticket")
	}
	return portalgen.GetTicket200JSONResponse(msgToTicketDetail(d)), nil
}

// ReplyTicket implements portalgen.StrictServerInterface.
func (s *Server) ReplyTicket(ctx context.Context, req portalgen.ReplyTicketRequestObject) (portalgen.ReplyTicketResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.msg.tickets.Reply(ctx, msgCustomer(p), req.TicketId.String(), req.Body.Body, msgIDs(req.Body.AttachmentIds))
	if err != nil {
		return nil, msgErr(ctx, err, "ticket")
	}
	return portalgen.ReplyTicket201JSONResponse(msgToTicketDetail(d)), nil
}

// CloseTicket implements portalgen.StrictServerInterface.
func (s *Server) CloseTicket(ctx context.Context, req portalgen.CloseTicketRequestObject) (portalgen.CloseTicketResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.msg.tickets.Close(ctx, tid, req.TicketId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "ticket")
	}
	return portalgen.CloseTicket200JSONResponse(msgToTicketDetail(d)), nil
}

// UploadTicketAttachment implements portalgen.StrictServerInterface.
func (s *Server) UploadTicketAttachment(ctx context.Context, req portalgen.UploadTicketAttachmentRequestObject) (portalgen.UploadTicketAttachmentResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	name, data, _, err := msgReadUpload(req.Body, support.MaxAttachment)
	if err != nil {
		return nil, err
	}
	a, err := s.msg.tickets.Upload(ctx, msgCustomer(p), name, data)
	if err != nil {
		return nil, msgErr(ctx, err, "file")
	}
	return portalgen.UploadTicketAttachment201JSONResponse(msgToStoredFile(a)), nil
}

// DownloadTicketAttachment implements portalgen.StrictServerInterface:
// files of the account's own tickets (or its own uploads not attached
// yet) only.
func (s *Server) DownloadTicketAttachment(ctx context.Context, req portalgen.DownloadTicketAttachmentRequestObject) (portalgen.DownloadTicketAttachmentResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	a, data, err := s.msg.tickets.Download(ctx, tid, req.AttachmentId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "attachment")
	}
	return msgFileResponse{name: a.FileName, contentType: a.ContentType, data: data}, nil
}

// msgFileResponse sends a stored file as a download with its own type,
// never rendered inline.
type msgFileResponse struct {
	name, contentType string
	data              []byte
}

func (f msgFileResponse) VisitDownloadTicketAttachmentResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Content-Length", strconv.Itoa(len(f.data)))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.data)
	return nil
}
