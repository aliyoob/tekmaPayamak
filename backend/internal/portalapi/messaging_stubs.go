package portalapi

// Temporary stubs of the operations not implemented yet (removed as each
// handler lands).

import (
	"context"

	"tekmapayamak/internal/portalapi/portalgen"
)

// GetDashboard: GET /dashboard — Balance, today vs yesterday, 30-day series, delivery by operator and alerts
func (s *Server) GetDashboard(_ context.Context, _ portalgen.GetDashboardRequestObject) (portalgen.GetDashboardResponseObject, error) {
	return nil, errNotImplemented
}

// ListTickets: GET /tickets — The account's support tickets
func (s *Server) ListTickets(_ context.Context, _ portalgen.ListTicketsRequestObject) (portalgen.ListTicketsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateTicket: POST /tickets — Open a ticket
func (s *Server) CreateTicket(_ context.Context, _ portalgen.CreateTicketRequestObject) (portalgen.CreateTicketResponseObject, error) {
	return nil, errNotImplemented
}

// UploadTicketAttachment: POST /tickets/attachments — Upload an attachment (JPEG, PNG or PDF, at most 10 MB)
func (s *Server) UploadTicketAttachment(_ context.Context, _ portalgen.UploadTicketAttachmentRequestObject) (portalgen.UploadTicketAttachmentResponseObject, error) {
	return nil, errNotImplemented
}

// DownloadTicketAttachment: GET /tickets/attachments/{attachmentId} — Download an attachment of one of the account's tickets
func (s *Server) DownloadTicketAttachment(_ context.Context, _ portalgen.DownloadTicketAttachmentRequestObject) (portalgen.DownloadTicketAttachmentResponseObject, error) {
	return nil, errNotImplemented
}

// GetTicket: GET /tickets/{ticketId} — A ticket with its conversation
func (s *Server) GetTicket(_ context.Context, _ portalgen.GetTicketRequestObject) (portalgen.GetTicketResponseObject, error) {
	return nil, errNotImplemented
}

// CloseTicket: POST /tickets/{ticketId}/close — Close a ticket
func (s *Server) CloseTicket(_ context.Context, _ portalgen.CloseTicketRequestObject) (portalgen.CloseTicketResponseObject, error) {
	return nil, errNotImplemented
}

// ReplyTicket: POST /tickets/{ticketId}/messages — Add a message (reopens an answered ticket)
func (s *Server) ReplyTicket(_ context.Context, _ portalgen.ReplyTicketRequestObject) (portalgen.ReplyTicketResponseObject, error) {
	return nil, errNotImplemented
}
