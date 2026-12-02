package portalapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
)

func msgToContact(c contacts.Contact) portalgen.Contact {
	out := portalgen.Contact{Id: uuid.MustParse(c.ID), Mobile: c.MSISDN, Name: msgNullString(c.Name), Fields: c.Fields,
		GroupIds: make([]uuid.UUID, 0, len(c.GroupIDs)), OptedOut: c.OptedOut, CreatedAt: c.CreatedAt.UTC(),
		UpdatedAt: c.UpdatedAt.UTC()}
	if out.Fields == nil {
		out.Fields = map[string]string{}
	}
	for _, g := range c.GroupIDs {
		if id, err := uuid.Parse(g); err == nil {
			out.GroupIds = append(out.GroupIds, id)
		}
	}
	return out
}

func msgToGroup(g contacts.Group) portalgen.ContactGroup {
	return portalgen.ContactGroup{Id: uuid.MustParse(g.ID), Name: g.Name, Size: g.Size, CreatedAt: g.CreatedAt.UTC()}
}

func msgIDs(in *[]uuid.UUID) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(*in))
	for i, id := range *in {
		out[i] = id.String()
	}
	return out
}

// ListContacts implements portalgen.StrictServerInterface.
func (s *Server) ListContacts(ctx context.Context, req portalgen.ListContactsRequestObject) (portalgen.ListContactsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	f := contacts.Filter{Query: strOrEmpty(q.Q)}
	if q.GroupId != nil {
		f.GroupID = q.GroupId.String()
	}
	page, err := s.msg.contacts.List(ctx, tid, f, pageLimit(q.Limit), cursor)
	if err != nil {
		return nil, msgErr(ctx, err, "contact")
	}
	out := portalgen.ContactPage{Items: make([]portalgen.Contact, len(page.Items)), Total: page.Total,
		NextCursor: msgNullString(strOrEmpty(encodeCursor(page.Next)))}
	for i, c := range page.Items {
		out.Items[i] = msgToContact(c)
	}
	return portalgen.ListContacts200JSONResponse(out), nil
}

// CreateContact implements portalgen.StrictServerInterface.
func (s *Server) CreateContact(ctx context.Context, req portalgen.CreateContactRequestObject) (portalgen.CreateContactResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := contacts.Input{Mobile: b.Mobile, Name: strOrEmpty(b.Name), GroupIDs: msgIDs(b.GroupIds)}
	if b.Fields != nil {
		in.Fields = *b.Fields
	}
	c, err := s.msg.contacts.Create(ctx, tid, in)
	if err != nil {
		return nil, msgErr(ctx, err, "group")
	}
	return portalgen.CreateContact201JSONResponse(msgToContact(c)), nil
}

// GetContact implements portalgen.StrictServerInterface.
func (s *Server) GetContact(ctx context.Context, req portalgen.GetContactRequestObject) (portalgen.GetContactResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.msg.contacts.Get(ctx, tid, req.ContactId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "contact")
	}
	return portalgen.GetContact200JSONResponse(msgToContact(c)), nil
}

// UpdateContact implements portalgen.StrictServerInterface (absent =
// unchanged, name null = cleared; fields and groupIds replace).
func (s *Server) UpdateContact(ctx context.Context, req portalgen.UpdateContactRequestObject) (portalgen.UpdateContactResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	var p contacts.Patch
	if b.Name.IsSpecified() {
		name := ""
		if !b.Name.IsNull() {
			name = b.Name.MustGet()
		}
		p.Name = &name
	}
	p.Fields = b.Fields
	if b.GroupIds != nil {
		g := msgIDs(b.GroupIds)
		p.GroupIDs = &g
	}
	c, err := s.msg.contacts.Update(ctx, tid, req.ContactId.String(), p)
	if err != nil {
		return nil, msgErr(ctx, err, "contact")
	}
	return portalgen.UpdateContact200JSONResponse(msgToContact(c)), nil
}

// DeleteContact implements portalgen.StrictServerInterface.
func (s *Server) DeleteContact(ctx context.Context, req portalgen.DeleteContactRequestObject) (portalgen.DeleteContactResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.msg.contacts.Delete(ctx, tid, req.ContactId.String()); err != nil {
		return nil, msgErr(ctx, err, "contact")
	}
	return portalgen.DeleteContact204Response{}, nil
}

// DeleteContacts implements portalgen.StrictServerInterface: ids of
// another account are ignored (not counted).
func (s *Server) DeleteContacts(ctx context.Context, req portalgen.DeleteContactsRequestObject) (portalgen.DeleteContactsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	n, err := s.msg.contacts.DeleteMany(ctx, tid, msgIDs(&req.Body.Ids))
	if err != nil {
		return nil, msgErr(ctx, err, "contact")
	}
	return portalgen.DeleteContacts200JSONResponse(portalgen.CountResult{Count: n}), nil
}

// msgReadUpload reads a multipart body: the part named file (at most max
// bytes) and the other fields (each at most 1 KiB).
func msgReadUpload(mr *multipart.Reader, max int64) (string, []byte, map[string]string, error) {
	if mr == nil {
		return "", nil, nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Expected a multipart/form-data body")
	}
	var (
		name   string
		data   []byte
		found  bool
		fields = map[string]string{}
	)
	tooBig := func(err error) bool {
		var mbe *http.MaxBytesError
		return errors.As(err, &mbe)
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if tooBig(err) {
				return "", nil, nil, msgTooLarge()
			}
			return "", nil, nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
		}
		limit := int64(1 << 10)
		if part.FormName() == "file" {
			limit = max
		}
		var buf bytes.Buffer
		n, err := io.Copy(&buf, io.LimitReader(part, limit+1))
		_ = part.Close()
		if err != nil {
			if tooBig(err) {
				return "", nil, nil, msgTooLarge()
			}
			return "", nil, nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
		}
		if n > limit {
			if part.FormName() == "file" {
				return "", nil, nil, msgTooLarge()
			}
			return "", nil, nil, msgFieldError(part.FormName(), "too_long", "field too long")
		}
		if part.FormName() == "file" {
			if !found {
				name, data, found = part.FileName(), buf.Bytes(), true
			}
			continue
		}
		fields[part.FormName()] = strings.TrimSpace(buf.String())
	}
	if !found {
		return "", nil, nil, msgFieldError("file", "required", "send the file in a part named file")
	}
	return name, data, fields, nil
}

// ImportContacts implements portalgen.StrictServerInterface.
func (s *Server) ImportContacts(ctx context.Context, req portalgen.ImportContactsRequestObject) (portalgen.ImportContactsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	name, data, fields, err := msgReadUpload(req.Body, contacts.MaxImportBytes)
	if err != nil {
		return nil, err
	}
	in := contacts.ImportInput{FileName: name, Data: data}
	if g := fields["groupId"]; g != "" {
		if _, err := uuid.Parse(g); err != nil {
			return nil, httpx.NotFound("group")
		}
		in.GroupID = g
	}
	rep, err := s.msg.contacts.Import(ctx, tid, in)
	if err != nil {
		return nil, msgErr(ctx, err, "group")
	}
	out := portalgen.ContactImportResult{Rows: rep.Rows, Created: rep.Created, Updated: rep.Updated,
		Duplicates: rep.Duplicates, Invalid: rep.Invalid}
	out.Issues = make([]struct {
		Reason portalgen.ContactImportResultIssuesReason `json:"reason"`
		Row    int                                       `json:"row"`
		Value  string                                    `json:"value"`
	}, len(rep.Issues))
	for i, is := range rep.Issues {
		out.Issues[i].Reason, out.Issues[i].Row, out.Issues[i].Value = portalgen.ContactImportResultIssuesReason(is.Reason), is.Row, is.Value
	}
	return portalgen.ImportContacts200JSONResponse(out), nil
}

// ExportContacts implements portalgen.StrictServerInterface: the phone
// book (or one group) as CSV, streamed.
func (s *Server) ExportContacts(ctx context.Context, req portalgen.ExportContactsRequestObject) (portalgen.ExportContactsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	group := ""
	if req.Params.GroupId != nil {
		group = req.Params.GroupId.String()
		if _, err := s.msg.contacts.GetGroup(ctx, tid, group); err != nil {
			return nil, msgErr(ctx, err, "group")
		}
	}
	return msgCSVResponse{name: "contacts.csv", write: func(w io.Writer) error {
		return s.msg.contacts.Export(ctx, tid, group, w)
	}}, nil
}

// ListContactGroups implements portalgen.StrictServerInterface.
func (s *Server) ListContactGroups(ctx context.Context, _ portalgen.ListContactGroupsRequestObject) (portalgen.ListContactGroupsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	gs, err := s.msg.contacts.ListGroups(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := portalgen.ContactGroupList{Items: make([]portalgen.ContactGroup, len(gs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, g := range gs {
		out.Items[i] = msgToGroup(g)
	}
	return portalgen.ListContactGroups200JSONResponse(out), nil
}

// CreateContactGroup implements portalgen.StrictServerInterface.
func (s *Server) CreateContactGroup(ctx context.Context, req portalgen.CreateContactGroupRequestObject) (portalgen.CreateContactGroupResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.msg.contacts.CreateGroup(ctx, tid, req.Body.Name)
	if err != nil {
		return nil, msgErr(ctx, err, "group")
	}
	return portalgen.CreateContactGroup201JSONResponse(msgToGroup(g)), nil
}

// RenameContactGroup implements portalgen.StrictServerInterface.
func (s *Server) RenameContactGroup(ctx context.Context, req portalgen.RenameContactGroupRequestObject) (portalgen.RenameContactGroupResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.msg.contacts.RenameGroup(ctx, tid, req.GroupId.String(), req.Body.Name)
	if err != nil {
		return nil, msgErr(ctx, err, "group")
	}
	return portalgen.RenameContactGroup200JSONResponse(msgToGroup(g)), nil
}

// DeleteContactGroup implements portalgen.StrictServerInterface.
func (s *Server) DeleteContactGroup(ctx context.Context, req portalgen.DeleteContactGroupRequestObject) (portalgen.DeleteContactGroupResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.msg.contacts.DeleteGroup(ctx, tid, req.GroupId.String()); err != nil {
		return nil, msgErr(ctx, err, "group")
	}
	return portalgen.DeleteContactGroup204Response{}, nil
}

func msgToFields(fs []contacts.Field) portalgen.ContactFieldList {
	out := portalgen.ContactFieldList{Items: make([]portalgen.ContactField, len(fs))}
	out.NextCursor.SetNull()
	for i, f := range fs {
		out.Items[i] = portalgen.ContactField{Key: f.Key, Label: f.Label}
	}
	return out
}

// ListContactFields implements portalgen.StrictServerInterface.
func (s *Server) ListContactFields(ctx context.Context, _ portalgen.ListContactFieldsRequestObject) (portalgen.ListContactFieldsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	fs, err := s.msg.contacts.ListFields(ctx, tid)
	if err != nil {
		return nil, err
	}
	return portalgen.ListContactFields200JSONResponse(msgToFields(fs)), nil
}

// ReplaceContactFields implements portalgen.StrictServerInterface.
func (s *Server) ReplaceContactFields(ctx context.Context, req portalgen.ReplaceContactFieldsRequestObject) (portalgen.ReplaceContactFieldsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	in := make([]contacts.Field, len(req.Body.Items))
	for i, f := range req.Body.Items {
		in[i] = contacts.Field{Key: f.Key, Label: f.Label}
	}
	fs, err := s.msg.contacts.ReplaceFields(ctx, tid, in)
	if err != nil {
		return nil, msgErr(ctx, err, "field")
	}
	return portalgen.ReplaceContactFields200JSONResponse(msgToFields(fs)), nil
}
