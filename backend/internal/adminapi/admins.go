package adminapi

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/httpx"
)

func mustUUID(s string) openapi_types.UUID {
	u, err := uuid.Parse(s)
	if err != nil {
		panic(fmt.Sprintf("adminapi: invalid uuid %q from storage", s))
	}
	return u
}

func rolesIn(rs []coreapi.RoleName) []iam.Role {
	out := make([]iam.Role, len(rs))
	for i, r := range rs {
		out[i] = iam.Role(r)
	}
	return out
}

func (s *Server) ListAdmins(ctx context.Context, req coreapi.ListAdminsRequestObject) (coreapi.ListAdminsResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.iam.ListAdmins(ctx, s.pool, strOrEmpty(req.Params.Q), pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, iamError(ctx, err)
	}
	out := coreapi.ListAdmins200JSONResponse{Items: make([]coreapi.Admin, len(items)), NextCursor: nullCursor(next)}
	for i, a := range items {
		out.Items[i] = adminView(a)
	}
	return out, nil
}

func (s *Server) CreateAdmin(ctx context.Context, req coreapi.CreateAdminRequestObject) (coreapi.CreateAdminResponseObject, error) {
	b := req.Body
	a, tp, err := s.iam.CreateAdmin(ctx, iam.CreateAdminInput{
		Name: b.Name, Email: string(b.Email), Mobile: strOrEmpty(b.Mobile), Roles: rolesIn(b.Roles),
	}, ctxAdminID(ctx))
	if err != nil {
		return nil, iamFieldError(ctx, err)
	}
	return coreapi.CreateAdmin201JSONResponse{Admin: adminView(a), TemporaryPassword: tp.Password, TemporaryPasswordExpiresAt: tp.ExpiresAt}, nil
}

// iamFieldError maps iam validation errors on admin input to field
// errors; other errors as iamError.
func iamFieldError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case contains(msg, "mobile"):
		return validationFailed(httpx.FieldError{Field: "mobile", Code: "invalid_value", Message: "is not a valid Iranian mobile number"})
	case contains(msg, "email"):
		return validationFailed(httpx.FieldError{Field: "email", Code: "invalid_format", Message: "has an invalid format"})
	case contains(msg, "name is required"):
		return validationFailed(httpx.FieldError{Field: "name", Code: "required", Message: "is required"})
	case contains(msg, "role"):
		return validationFailed(httpx.FieldError{Field: "roles", Code: "invalid_value", Message: "is not an allowed value"})
	}
	return iamError(ctx, err)
}

func (s *Server) GetAdmin(ctx context.Context, req coreapi.GetAdminRequestObject) (coreapi.GetAdminResponseObject, error) {
	a, err := s.iam.GetAdmin(ctx, s.pool, req.AdminId.String())
	if err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.GetAdmin200JSONResponse(adminView(a)), nil
}

func (s *Server) UpdateAdmin(ctx context.Context, req coreapi.UpdateAdminRequestObject) (coreapi.UpdateAdminResponseObject, error) {
	b := req.Body
	var p iam.AdminPatch
	p.Name = b.Name
	if b.Mobile.IsSpecified() {
		m := ""
		if !b.Mobile.IsNull() {
			m, _ = b.Mobile.Get()
		}
		p.Mobile = &m
	}
	if b.Roles != nil {
		p.Roles = rolesIn(*b.Roles)
	}
	if b.Status != nil {
		st := iam.AdminStatus(*b.Status)
		p.Status = &st
	}
	a, err := s.iam.UpdateAdmin(ctx, ctxAdminID(ctx), req.AdminId.String(), p)
	if err != nil {
		return nil, iamFieldError(ctx, err)
	}
	return coreapi.UpdateAdmin200JSONResponse(adminView(a)), nil
}

func (s *Server) ResetAdminTotp(ctx context.Context, req coreapi.ResetAdminTotpRequestObject) (coreapi.ResetAdminTotpResponseObject, error) {
	if err := s.iam.ResetTOTP(ctx, ctxAdminID(ctx), req.AdminId.String()); err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.ResetAdminTotp204Response{}, nil
}

func (s *Server) ResetAdminPassword(ctx context.Context, req coreapi.ResetAdminPasswordRequestObject) (coreapi.ResetAdminPasswordResponseObject, error) {
	tp, err := s.iam.ResetPassword(ctx, ctxAdminID(ctx), req.AdminId.String())
	if err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.ResetAdminPassword200JSONResponse{TemporaryPassword: tp.Password, ExpiresAt: tp.ExpiresAt}, nil
}

// roleOrder is the RoleName enum order of core.yaml.
var roleOrder = []iam.Role{iam.RoleSuperAdmin, iam.RoleFinance, iam.RoleSupport, iam.RoleCompliance, iam.RoleOperations, iam.RoleReadOnly}

func (s *Server) ListRoles(ctx context.Context, _ coreapi.ListRolesRequestObject) (coreapi.ListRolesResponseObject, error) {
	out := coreapi.ListRoles200JSONResponse{Items: make([]coreapi.Role, 0, len(roleOrder)), NextCursor: nullCursor("")}
	for _, r := range roleOrder {
		perms := iam.PermissionsFor(r)
		role := coreapi.Role{Name: coreapi.RoleName(r), Permissions: make([]coreapi.Permission, len(perms))}
		for i, p := range perms {
			role.Permissions[i] = coreapi.Permission(p)
		}
		out.Items = append(out.Items, role)
	}
	return out, nil
}

func (s *Server) ListAuditLogs(ctx context.Context, req coreapi.ListAuditLogsRequestObject) (coreapi.ListAuditLogsResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	f := audit.Filter{EntityType: strOrEmpty(p.EntityType), EntityID: strOrEmpty(p.EntityId), Action: strOrEmpty(p.Action),
		From: timeOrZero(p.From), To: timeOrZero(p.To)}
	if p.ActorId != nil {
		f.ActorID = p.ActorId.String()
	}
	items, next, err := audit.List(ctx, s.pool, f, pageLimit(p.Limit), after)
	if err != nil {
		return nil, err
	}
	out := coreapi.ListAuditLogs200JSONResponse{Items: make([]coreapi.AuditLog, len(items)), NextCursor: nullCursor(next)}
	for i, l := range items {
		v := coreapi.AuditLog{
			Id: mustUUID(l.ID), ActorType: coreapi.AuditLogActorType(l.ActorType), Action: l.Action,
			EntityType: l.EntityType, CreatedAt: l.CreatedAt,
			ActorId: nullString(l.ActorID), ActorName: nullString(l.ActorName), EntityId: nullString(l.EntityID),
			Ip: nullString(l.IP), RequestId: nullString(l.RequestID),
		}
		v.Before.SetNull()
		if l.Before != nil {
			v.Before.Set(l.Before)
		}
		v.After.SetNull()
		if l.After != nil {
			v.After.Set(l.After)
		}
		out.Items[i] = v
	}
	return out, nil
}
