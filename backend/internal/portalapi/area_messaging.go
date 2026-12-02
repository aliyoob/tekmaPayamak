package portalapi

// Generated stubs: the area owner replaces this file with real handlers.

import (
	"context"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/portalapi/portalgen"
)

// messagingArea holds the services of the messaging, lines, dashboard, contacts, support operations.
type messagingArea struct{}

func newMessagingArea(s *Server, a *app.App) (*messagingArea, error) {
	_, _ = s, a
	return &messagingArea{}, nil
}

// ListInbound: GET /inbound — Messages received on the account's lines
func (s *Server) ListInbound(_ context.Context, _ portalgen.ListInboundRequestObject) (portalgen.ListInboundResponseObject, error) {
	return nil, errNotImplemented
}

// ListMessageRequests: GET /message-requests — Send requests with per-status counts
func (s *Server) ListMessageRequests(_ context.Context, _ portalgen.ListMessageRequestsRequestObject) (portalgen.ListMessageRequestsResponseObject, error) {
	return nil, errNotImplemented
}

// GetMessageRequest: GET /message-requests/{requestId} — One send request
func (s *Server) GetMessageRequest(_ context.Context, _ portalgen.GetMessageRequestRequestObject) (portalgen.GetMessageRequestResponseObject, error) {
	return nil, errNotImplemented
}

// CancelMessageRequest: POST /message-requests/{requestId}/cancel — Cancel the messages of a request that have not been sent yet
func (s *Server) CancelMessageRequest(_ context.Context, _ portalgen.CancelMessageRequestRequestObject) (portalgen.CancelMessageRequestResponseObject, error) {
	return nil, errNotImplemented
}

// ListMessages: GET /messages — Search messages
func (s *Server) ListMessages(_ context.Context, _ portalgen.ListMessagesRequestObject) (portalgen.ListMessagesResponseObject, error) {
	return nil, errNotImplemented
}

// ExportMessages: GET /messages/export — Download matching messages as CSV (UTF-8 with BOM, opens in Excel)
func (s *Server) ExportMessages(_ context.Context, _ portalgen.ExportMessagesRequestObject) (portalgen.ExportMessagesResponseObject, error) {
	return nil, errNotImplemented
}

// GetMessage: GET /messages/{messageId} — One message with its status timeline
func (s *Server) GetMessage(_ context.Context, _ portalgen.GetMessageRequestObject) (portalgen.GetMessageResponseObject, error) {
	return nil, errNotImplemented
}

// SendOtpTest: POST /sms/otp-test — Send an approved OTP template to the caller's own mobile
func (s *Server) SendOtpTest(_ context.Context, _ portalgen.SendOtpTestRequestObject) (portalgen.SendOtpTestResponseObject, error) {
	return nil, errNotImplemented
}

// QuoteSms: POST /sms/quote — Preview recipients, parts and cost of a send without sending
func (s *Server) QuoteSms(_ context.Context, _ portalgen.QuoteSmsRequestObject) (portalgen.QuoteSmsResponseObject, error) {
	return nil, errNotImplemented
}

// SendSms: POST /sms/send — Send (or schedule) an SMS to numbers, contact groups or per-recipient bodies
func (s *Server) SendSms(_ context.Context, _ portalgen.SendSmsRequestObject) (portalgen.SendSmsResponseObject, error) {
	return nil, errNotImplemented
}

// ListTemplates: GET /templates — The account's templates
func (s *Server) ListTemplates(_ context.Context, _ portalgen.ListTemplatesRequestObject) (portalgen.ListTemplatesResponseObject, error) {
	return nil, errNotImplemented
}

// CreateTemplate: POST /templates — Request a new template (reviewed by an admin)
func (s *Server) CreateTemplate(_ context.Context, _ portalgen.CreateTemplateRequestObject) (portalgen.CreateTemplateResponseObject, error) {
	return nil, errNotImplemented
}

// GetTemplate: GET /templates/{templateId} — One template
func (s *Server) GetTemplate(_ context.Context, _ portalgen.GetTemplateRequestObject) (portalgen.GetTemplateResponseObject, error) {
	return nil, errNotImplemented
}

// ListLineRequests: GET /line-requests — Dedicated line and service conversion requests
func (s *Server) ListLineRequests(_ context.Context, _ portalgen.ListLineRequestsRequestObject) (portalgen.ListLineRequestsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateLineRequest: POST /line-requests — Request a dedicated line or a service-class conversion
func (s *Server) CreateLineRequest(_ context.Context, _ portalgen.CreateLineRequestRequestObject) (portalgen.CreateLineRequestResponseObject, error) {
	return nil, errNotImplemented
}

// CancelLineRequest: POST /line-requests/{lineRequestId}/cancel — Withdraw an open request
func (s *Server) CancelLineRequest(_ context.Context, _ portalgen.CancelLineRequestRequestObject) (portalgen.CancelLineRequestResponseObject, error) {
	return nil, errNotImplemented
}

// ListLines: GET /lines — Lines the account may send from (own and shared)
func (s *Server) ListLines(_ context.Context, _ portalgen.ListLinesRequestObject) (portalgen.ListLinesResponseObject, error) {
	return nil, errNotImplemented
}

// GetDashboard: GET /dashboard — Balance, today vs yesterday, 30-day series, delivery by operator and alerts
func (s *Server) GetDashboard(_ context.Context, _ portalgen.GetDashboardRequestObject) (portalgen.GetDashboardResponseObject, error) {
	return nil, errNotImplemented
}

// ListContactFields: GET /contact-fields — Custom contact fields (usable as `{key}` in message bodies)
func (s *Server) ListContactFields(_ context.Context, _ portalgen.ListContactFieldsRequestObject) (portalgen.ListContactFieldsResponseObject, error) {
	return nil, errNotImplemented
}

// ReplaceContactFields: PUT /contact-fields — Replace the custom field definitions (at most 20)
func (s *Server) ReplaceContactFields(_ context.Context, _ portalgen.ReplaceContactFieldsRequestObject) (portalgen.ReplaceContactFieldsResponseObject, error) {
	return nil, errNotImplemented
}

// ListContactGroups: GET /contact-groups — Contact groups with their sizes
func (s *Server) ListContactGroups(_ context.Context, _ portalgen.ListContactGroupsRequestObject) (portalgen.ListContactGroupsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateContactGroup: POST /contact-groups — Create a group
func (s *Server) CreateContactGroup(_ context.Context, _ portalgen.CreateContactGroupRequestObject) (portalgen.CreateContactGroupResponseObject, error) {
	return nil, errNotImplemented
}

// DeleteContactGroup: DELETE /contact-groups/{groupId} — Delete a group (its contacts stay in the book)
func (s *Server) DeleteContactGroup(_ context.Context, _ portalgen.DeleteContactGroupRequestObject) (portalgen.DeleteContactGroupResponseObject, error) {
	return nil, errNotImplemented
}

// RenameContactGroup: PATCH /contact-groups/{groupId} — Rename a group
func (s *Server) RenameContactGroup(_ context.Context, _ portalgen.RenameContactGroupRequestObject) (portalgen.RenameContactGroupResponseObject, error) {
	return nil, errNotImplemented
}

// ListContacts: GET /contacts — Search the phone book
func (s *Server) ListContacts(_ context.Context, _ portalgen.ListContactsRequestObject) (portalgen.ListContactsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateContact: POST /contacts — Add a contact
func (s *Server) CreateContact(_ context.Context, _ portalgen.CreateContactRequestObject) (portalgen.CreateContactResponseObject, error) {
	return nil, errNotImplemented
}

// DeleteContacts: POST /contacts/delete — Delete several contacts at once
func (s *Server) DeleteContacts(_ context.Context, _ portalgen.DeleteContactsRequestObject) (portalgen.DeleteContactsResponseObject, error) {
	return nil, errNotImplemented
}

// ExportContacts: GET /contacts/export — Download the phone book (or one group) as CSV
func (s *Server) ExportContacts(_ context.Context, _ portalgen.ExportContactsRequestObject) (portalgen.ExportContactsResponseObject, error) {
	return nil, errNotImplemented
}

// ImportContacts: POST /contacts/import — Import contacts from a CSV or Excel (.xlsx) file
func (s *Server) ImportContacts(_ context.Context, _ portalgen.ImportContactsRequestObject) (portalgen.ImportContactsResponseObject, error) {
	return nil, errNotImplemented
}

// DeleteContact: DELETE /contacts/{contactId} — Delete a contact
func (s *Server) DeleteContact(_ context.Context, _ portalgen.DeleteContactRequestObject) (portalgen.DeleteContactResponseObject, error) {
	return nil, errNotImplemented
}

// GetContact: GET /contacts/{contactId} — One contact
func (s *Server) GetContact(_ context.Context, _ portalgen.GetContactRequestObject) (portalgen.GetContactResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateContact: PATCH /contacts/{contactId} — Change a contact
func (s *Server) UpdateContact(_ context.Context, _ portalgen.UpdateContactRequestObject) (portalgen.UpdateContactResponseObject, error) {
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
