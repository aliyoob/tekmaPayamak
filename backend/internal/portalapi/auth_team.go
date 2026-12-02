package portalapi

// Account and team operations (account, team tags): the active account,
// its activity log, members and invitations. Everything is scoped by the
// session's active account; ids of another account answer 404.

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// GetAccount: GET /account — The active customer account
func (s *Server) GetAccount(ctx context.Context, _ portalgen.GetAccountRequestObject) (portalgen.GetAccountResponseObject, error) {
	acc, err := s.account(ctx, tenantOf(ctx))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.GetAccount200JSONResponse(acc), nil
}

// UpdateAccount: PATCH /account — Rename the account
func (s *Server) UpdateAccount(ctx context.Context, req portalgen.UpdateAccountRequestObject) (portalgen.UpdateAccountResponseObject, error) {
	tid := tenantOf(ctx)
	if req.Body.Name != nil {
		name := strings.TrimSpace(*req.Body.Name)
		if n := utf8.RuneCountInString(name); n < 2 || n > 150 {
			e := httpx.Unprocessable("validation_failed", "Validation failed")
			e.Fields = []httpx.FieldError{{Field: "name", Code: "length", Message: "2 to 150 characters"}}
			return nil, e
		}
		if _, err := s.auth.tenants.Update(ctx, tid, tenant.Patch{Name: tenant.Optional[string]{Set: true, Value: name}}); err != nil {
			return nil, authErr(ctx, err)
		}
	}
	acc, err := s.account(ctx, tid)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.UpdateAccount200JSONResponse(acc), nil
}

// ListActivity: GET /account/activity — Who did what in this account.
// Admin and system entries show neither a name nor an IP.
func (s *Server) ListActivity(ctx context.Context, req portalgen.ListActivityRequestObject) (portalgen.ListActivityResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := audit.ListByTenant(ctx, s.pool, tenantOf(ctx), pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListActivity200JSONResponse{Items: []portalgen.ActivityEntry{}, NextCursor: authCursor(next)}
	for _, l := range items {
		e := portalgen.ActivityEntry{Id: authUUID(l.ID), ActorType: portalgen.ActivityEntryActorType(l.ActorType),
			Action: l.Action, EntityType: l.EntityType, EntityId: authNullStr(l.EntityID), CreatedAt: l.CreatedAt,
			ActorName: authNullStr(""), Ip: authNullStr("")}
		if l.ActorType == audit.ActorCustomer || l.ActorType == audit.ActorAPIKey {
			e.ActorName, e.Ip = authNullStr(l.ActorName), authNullStr(l.IP)
		}
		out.Items = append(out.Items, e)
	}
	return out, nil
}

func memberView(m customers.Member, me string) portalgen.Member {
	return portalgen.Member{UserId: authUUID(m.UserID), Name: m.Name, Mobile: m.Mobile, Role: portalgen.Role(m.Role),
		JoinedAt: m.JoinedAt, IsYou: m.UserID == me}
}

// ListMembers: GET /members — Members of the account
func (s *Server) ListMembers(ctx context.Context, _ portalgen.ListMembersRequestObject) (portalgen.ListMembersResponseObject, error) {
	p := principalFrom(ctx)
	list, err := s.auth.users.ListMembers(ctx, p.TenantID)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListMembers200JSONResponse{Items: []portalgen.Member{}, NextCursor: authNoCursor()}
	for _, m := range list {
		out.Items = append(out.Items, memberView(m, p.UserID))
	}
	return out, nil
}

// UpdateMember: PATCH /members/{userId} — Change a member's role
func (s *Server) UpdateMember(ctx context.Context, req portalgen.UpdateMemberRequestObject) (portalgen.UpdateMemberResponseObject, error) {
	p := principalFrom(ctx)
	m, err := s.auth.users.UpdateMemberRole(ctx, p.TenantID, p.UserID, req.UserId.String(), customers.Role(req.Body.Role))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.UpdateMember200JSONResponse(memberView(m, p.UserID)), nil
}

// RemoveMember: DELETE /members/{userId} — Remove a member (a member may
// remove themselves, i.e. leave; their session in the account ends).
func (s *Server) RemoveMember(ctx context.Context, req portalgen.RemoveMemberRequestObject) (portalgen.RemoveMemberResponseObject, error) {
	p := principalFrom(ctx)
	if err := s.auth.users.RemoveMember(ctx, p.TenantID, req.UserId.String()); err != nil {
		return nil, authErr(ctx, err)
	}
	if req.UserId.String() == p.UserID {
		s.setSessionCookie(ctx, "", time.Time{})
	}
	return portalgen.RemoveMember204Response{}, nil
}

func invitationView(inv customers.Invitation) portalgen.Invitation {
	return portalgen.Invitation{Id: authUUID(inv.ID), Mobile: inv.Mobile, Role: portalgen.Role(inv.Role), InvitedBy: inv.InvitedBy,
		CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt}
}

// ListInvitations: GET /invitations — Pending invitations of the account
func (s *Server) ListInvitations(ctx context.Context, _ portalgen.ListInvitationsRequestObject) (portalgen.ListInvitationsResponseObject, error) {
	list, err := s.auth.users.ListInvitations(ctx, tenantOf(ctx))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListInvitations200JSONResponse{Items: []portalgen.Invitation{}, NextCursor: authNoCursor()}
	for _, inv := range list {
		out.Items = append(out.Items, invitationView(inv))
	}
	return out, nil
}

// CreateInvitation: POST /invitations — Invite a mobile to the account
func (s *Server) CreateInvitation(ctx context.Context, req portalgen.CreateInvitationRequestObject) (portalgen.CreateInvitationResponseObject, error) {
	p := principalFrom(ctx)
	inv, err := s.auth.users.CreateInvitation(ctx, p.TenantID, p.UserID, req.Body.Mobile, customers.Role(req.Body.Role))
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.CreateInvitation201JSONResponse(invitationView(inv)), nil
}

// RevokeInvitation: DELETE /invitations/{invitationId} — Revoke a pending invitation
func (s *Server) RevokeInvitation(ctx context.Context, req portalgen.RevokeInvitationRequestObject) (portalgen.RevokeInvitationResponseObject, error) {
	if err := s.auth.users.RevokeInvitation(ctx, tenantOf(ctx), req.InvitationId.String()); err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.RevokeInvitation204Response{}, nil
}
