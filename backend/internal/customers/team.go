package customers

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
)

// Invitable reports whether r may be given by an invitation or a role
// change (every role but owner).
func (r Role) Invitable() bool { return r.Valid() && r != RoleOwner }

// RolesWith returns the roles that grant p, in a stable order.
func RolesWith(p Permission) []Role {
	var out []Role
	for _, r := range []Role{RoleOwner, RoleAdmin, RoleFinance, RoleSender, RoleDeveloper, RoleViewer} {
		if r.Has(p) {
			out = append(out, r)
		}
	}
	return out
}

func roleStrings(rs []Role) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = string(r)
	}
	return out
}

// ---------------------------------------------------------------- invitations

// Invitation is a pending invitation of an account (Invitation in the
// spec); AccountName is set for the invitee's view (PendingInvitation).
type Invitation struct {
	ID          string
	TenantID    string
	AccountName string
	Mobile      string
	Role        Role
	InvitedBy   string // inviter's name
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

const invitationCols = `i.id, i.tenant_id, t.name, i.mobile, i.role, u.name, i.created_at, i.expires_at`

const invitationFrom = ` FROM customer_invitations i JOIN tenants t ON t.id = i.tenant_id JOIN customer_users u ON u.id = i.invited_by`

func scanInvitation(row pgx.Row) (Invitation, error) {
	var inv Invitation
	var id, tid uuid.UUID
	var role string
	if err := row.Scan(&id, &tid, &inv.AccountName, &inv.Mobile, &role, &inv.InvitedBy, &inv.CreatedAt, &inv.ExpiresAt); err != nil {
		if db.IsNotFound(err) {
			return Invitation{}, ErrNotFound
		}
		return Invitation{}, err
	}
	inv.ID, inv.TenantID, inv.Role = id.String(), tid.String(), Role(role)
	inv.CreatedAt, inv.ExpiresAt = inv.CreatedAt.UTC(), inv.ExpiresAt.UTC()
	return inv, nil
}

func collectInvitations(rows pgx.Rows) ([]Invitation, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invitation, error) { return scanInvitation(r) })
}

// CreateInvitation invites mobile to tenantID with role on behalf of
// inviterID (the actor in ctx) and sends the invitee an SMS. Errors:
// ErrInvalidMobile, ErrInvalidInput (role), ErrAlreadyMember,
// ErrAlreadyInvited.
func (s *Service) CreateInvitation(ctx context.Context, tenantID, inviterID, mobile string, role Role) (Invitation, error) {
	m, err := msisdn.Normalize(mobile)
	if err != nil {
		return Invitation{}, ErrInvalidMobile
	}
	if !role.Invitable() {
		return Invitation{}, fmt.Errorf("%w: role", ErrInvalidInput)
	}
	tid, err1 := uuid.Parse(tenantID)
	iid, err2 := uuid.Parse(inviterID)
	if err1 != nil || err2 != nil {
		return Invitation{}, ErrNotFound
	}
	now := s.now()
	var out Invitation
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_memberships m JOIN customer_users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND u.mobile = $2)`, tid, m).Scan(&member); err != nil {
			return err
		}
		if member {
			return ErrAlreadyMember
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_invitations SET status = 'expired'
			WHERE tenant_id = $1 AND mobile = $2 AND status = 'pending' AND expires_at <= $3`, tid, m, now); err != nil {
			return err
		}
		id := ids.New()
		_, err := tx.Exec(ctx, `INSERT INTO customer_invitations (id, tenant_id, mobile, role, status, invited_by, created_at, expires_at)
			VALUES ($1, $2, $3, $4, 'pending', $5, $6, $7)`, id, tid, m, string(role), iid, now, now.Add(s.cfg.InvitationTTL))
		if db.IsUniqueViolation(err, "customer_invitations_pending_key") {
			return ErrAlreadyInvited
		}
		if err != nil {
			return err
		}
		if out, err = scanInvitation(tx.QueryRow(ctx, `SELECT `+invitationCols+invitationFrom+` WHERE i.id = $1`, id)); err != nil {
			return err
		}
		if s.msg != nil {
			text := "شما به حساب «" + out.AccountName + "» در تکما پیامک دعوت شده‌اید. برای پذیرش، با همین شماره وارد شوید یا ثبت‌نام کنید: " +
				s.cfg.PortalOrigin + "/login"
			if err := s.msg.QueueSMS(ctx, tx, m, text); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "member.invite", EntityType: "customer_invitation", EntityID: out.ID,
			TenantID: tenantID, After: map[string]any{"mobile": m, "role": role, "expiresAt": out.ExpiresAt}})
	})
	return out, err
}

// ListInvitations returns tenantID's pending, unexpired invitations,
// newest first (at most 200).
func (s *Service) ListInvitations(ctx context.Context, tenantID string) ([]Invitation, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT `+invitationCols+invitationFrom+`
		WHERE i.tenant_id = $1 AND i.status = 'pending' AND i.expires_at > $2 ORDER BY i.id DESC LIMIT 200`, tid, s.now())
	if err != nil {
		return nil, err
	}
	return collectInvitations(rows)
}

// RevokeInvitation revokes a pending invitation of tenantID (ErrNotFound
// otherwise).
func (s *Service) RevokeInvitation(ctx context.Context, tenantID, id string) error {
	tid, err1 := uuid.Parse(tenantID)
	iid, err2 := uuid.Parse(id)
	if err1 != nil || err2 != nil {
		return ErrNotFound
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var mobile string
		err := tx.QueryRow(ctx, `UPDATE customer_invitations SET status = 'revoked', decided_at = $3
			WHERE id = $1 AND tenant_id = $2 AND status = 'pending' RETURNING mobile`, iid, tid, now).Scan(&mobile)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "invitation.revoke", EntityType: "customer_invitation", EntityID: id,
			TenantID: tenantID, After: map[string]any{"mobile": mobile}})
	})
}

// PendingInvitationsFor returns the pending, unexpired invitations
// addressed to the canonical mobile m, newest first.
func (s *Service) PendingInvitationsFor(ctx context.Context, q db.Querier, m string) ([]Invitation, error) {
	rows, err := q.Query(ctx, `SELECT `+invitationCols+invitationFrom+`
		WHERE i.mobile = $1 AND i.status = 'pending' AND i.expires_at > $2 ORDER BY i.id DESC LIMIT 50`, m, s.now())
	if err != nil {
		return nil, err
	}
	return collectInvitations(rows)
}

// lockInvitationFor loads a pending invitation addressed to userID's
// mobile for update, with the user's id and name: ErrNotFound for another
// mobile's or a decided invitation. expired reports that it is past its
// expiry.
func (s *Service) lockInvitationFor(ctx context.Context, tx pgx.Tx, userID, invitationID string, now time.Time) (inv Invitation, uid uuid.UUID, name string, expired bool, err error) {
	var err1, err2 error
	uid, err1 = uuid.Parse(userID)
	iid, err2 := uuid.Parse(invitationID)
	if err1 != nil || err2 != nil {
		return inv, uid, "", false, ErrNotFound
	}
	var mobile string
	if err = tx.QueryRow(ctx, `SELECT name, mobile FROM customer_users WHERE id = $1`, uid).Scan(&name, &mobile); err != nil {
		if db.IsNotFound(err) {
			err = ErrSessionInvalid
		}
		return inv, uid, "", false, err
	}
	inv, err = scanInvitation(tx.QueryRow(ctx, `SELECT `+invitationCols+invitationFrom+`
		WHERE i.id = $1 AND i.mobile = $2 AND i.status = 'pending' FOR UPDATE OF i`, iid, mobile))
	if err != nil {
		return inv, uid, name, false, err
	}
	return inv, uid, name, !inv.ExpiresAt.After(now), nil
}

// AcceptInvitation joins userID to the account of a pending invitation
// addressed to the user's mobile, makes it the active account of
// sessionID and tells the account's team managers. It returns the
// account's id. Errors: ErrNotFound, ErrInvitationExpired.
func (s *Service) AcceptInvitation(ctx context.Context, userID, sessionID, invitationID string) (string, error) {
	now := s.now()
	var tenantID string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		inv, uid, name, expired, err := s.lockInvitationFor(ctx, tx, userID, invitationID, now)
		if err != nil {
			return err
		}
		if expired {
			return ErrInvitationExpired
		}
		tenantID = inv.TenantID
		if _, err := tx.Exec(ctx, `INSERT INTO customer_memberships (tenant_id, user_id, role, invited_by, created_at, updated_at)
			SELECT $1, $2, $3, invited_by, $4, $4 FROM customer_invitations WHERE id = $5
			ON CONFLICT (tenant_id, user_id) DO NOTHING`, inv.TenantID, uid, string(inv.Role), now, inv.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_invitations SET status = 'accepted', decided_at = $2, decided_by = $3 WHERE id = $1`,
			inv.ID, now, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_sessions SET tenant_id = $3 WHERE id = $1 AND user_id = $2`,
			sessionID, uid, inv.TenantID); err != nil {
			return err
		}
		actx := asCustomer(ctx, userID, name, inv.TenantID)
		if s.msg != nil {
			if err := s.msg.Notify(actx, tx, notify.Event{TenantID: inv.TenantID, Kind: notify.KindInvitation,
				Title: "عضو تازه به تیم پیوست", Body: name + " دعوت را پذیرفت و به حساب پیوست.", Link: "/team"}); err != nil {
				return err
			}
		}
		return audit.Record(actx, tx, now, audit.Entry{Action: "invitation.accept", EntityType: "customer_invitation", EntityID: inv.ID,
			After: map[string]any{"userId": userID, "role": inv.Role}})
	})
	return tenantID, err
}

// DeclineInvitation declines a pending invitation addressed to userID's
// mobile, expired or not (ErrNotFound otherwise).
func (s *Service) DeclineInvitation(ctx context.Context, userID, invitationID string) error {
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		inv, uid, name, _, err := s.lockInvitationFor(ctx, tx, userID, invitationID, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_invitations SET status = 'declined', decided_at = $2, decided_by = $3 WHERE id = $1`,
			inv.ID, now, uid); err != nil {
			return err
		}
		return audit.Record(asCustomer(ctx, userID, name, inv.TenantID), tx, now, audit.Entry{Action: "invitation.decline",
			EntityType: "customer_invitation", EntityID: inv.ID})
	})
}

// ---------------------------------------------------------------- members

// Member is a member of an account (Member in the spec).
type Member struct {
	UserID   string
	Name     string
	Mobile   string
	Role     Role
	JoinedAt time.Time
}

const memberCols = `m.user_id, u.name, u.mobile, m.role, m.created_at`

func scanMember(row pgx.Row) (Member, error) {
	var mb Member
	var uid uuid.UUID
	var role string
	if err := row.Scan(&uid, &mb.Name, &mb.Mobile, &role, &mb.JoinedAt); err != nil {
		if db.IsNotFound(err) {
			return Member{}, ErrNotFound
		}
		return Member{}, err
	}
	mb.UserID, mb.Role, mb.JoinedAt = uid.String(), Role(role), mb.JoinedAt.UTC()
	return mb, nil
}

// ListMembers returns tenantID's members, owner first, then by join time
// (at most 500).
func (s *Service) ListMembers(ctx context.Context, tenantID string) ([]Member, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT `+memberCols+` FROM customer_memberships m JOIN customer_users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 ORDER BY (m.role = 'owner') DESC, m.created_at, m.user_id LIMIT 500`, tid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) { return scanMember(r) })
}

// lockMember loads userID's membership in tenantID for update.
func lockMember(ctx context.Context, tx pgx.Tx, tenantID, userID string) (Member, uuid.UUID, uuid.UUID, error) {
	tid, err1 := uuid.Parse(tenantID)
	uid, err2 := uuid.Parse(userID)
	if err1 != nil || err2 != nil {
		return Member{}, uuid.Nil, uuid.Nil, ErrNotFound
	}
	mb, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+` FROM customer_memberships m JOIN customer_users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 AND m.user_id = $2 FOR UPDATE OF m`, tid, uid))
	return mb, tid, uid, err
}

// UpdateMemberRole changes userID's role in tenantID on behalf of
// actorID. The owner's role never changes and nobody becomes owner
// (ErrOwnerImmutable); members cannot change their own role
// (ErrSelfChange). The new role applies to the member's live sessions at
// once.
func (s *Service) UpdateMemberRole(ctx context.Context, tenantID, actorID, userID string, role Role) (Member, error) {
	if role == RoleOwner {
		return Member{}, ErrOwnerImmutable
	}
	if !role.Invitable() {
		return Member{}, fmt.Errorf("%w: role", ErrInvalidInput)
	}
	now := s.now()
	var out Member
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, tid, uid, err := lockMember(ctx, tx, tenantID, userID)
		if err != nil {
			return err
		}
		switch {
		case before.Role == RoleOwner:
			return ErrOwnerImmutable
		case userID == actorID:
			return ErrSelfChange
		}
		out = before
		if before.Role == role {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_memberships SET role = $3, updated_at = $4 WHERE tenant_id = $1 AND user_id = $2`,
			tid, uid, string(role), now); err != nil {
			return err
		}
		out.Role = role
		return audit.Record(ctx, tx, now, audit.Entry{Action: "member.update", EntityType: "customer_user", EntityID: userID,
			TenantID: tenantID, Before: map[string]any{"role": before.Role}, After: map[string]any{"role": role}})
	})
	return out, err
}

// RemoveMember removes userID from tenantID on behalf of the actor in ctx
// and ends the member's sessions in that account. The owner cannot be
// removed (ErrOwnerImmutable).
func (s *Service) RemoveMember(ctx context.Context, tenantID, userID string) error {
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, tid, uid, err := lockMember(ctx, tx, tenantID, userID)
		if err != nil {
			return err
		}
		if before.Role == RoleOwner {
			return ErrOwnerImmutable
		}
		if _, err := tx.Exec(ctx, `DELETE FROM customer_memberships WHERE tenant_id = $1 AND user_id = $2`, tid, uid); err != nil {
			return err
		}
		if err := revokeSessions(ctx, tx, uid, "", tenantID, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "member.remove", EntityType: "customer_user", EntityID: userID,
			TenantID: tenantID, Before: map[string]any{"name": before.Name, "role": before.Role}})
	})
}

// ---------------------------------------------------------------- notify.Directory

// Recipients implements notify.Directory: userID only (if still a member),
// or every member of tenantID whose role grants notify.Audience(kind). The
// email is given only once verified.
func (s *Service) Recipients(ctx context.Context, q db.Querier, tenantID, userID string, kind notify.Kind) ([]notify.Recipient, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, nil
	}
	var uid any
	var roles []string
	if userID != "" {
		u, err := uuid.Parse(userID)
		if err != nil {
			return nil, nil
		}
		uid = u
	} else {
		roles = roleStrings(RolesWith(Permission(notify.Audience(kind))))
	}
	rows, err := q.Query(ctx, `SELECT u.id::text, u.mobile, CASE WHEN u.email_verified_at IS NOT NULL THEN coalesce(u.email, '') ELSE '' END
		FROM customer_memberships m JOIN customer_users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 AND ($2::uuid IS NULL OR m.user_id = $2) AND ($3::text[] IS NULL OR m.role = ANY($3::text[]))
		ORDER BY m.created_at, m.user_id`, tid, uid, roles)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (notify.Recipient, error) {
		var rc notify.Recipient
		err := r.Scan(&rc.UserID, &rc.Mobile, &rc.Email)
		return rc, err
	})
}

// Watchers implements notify.Directory: every (account, member) pair whose
// role grants notify.Audience(kind).
func (s *Service) Watchers(ctx context.Context, q db.Querier, kind notify.Kind) ([]notify.Watcher, error) {
	roles := roleStrings(RolesWith(Permission(notify.Audience(kind))))
	rows, err := q.Query(ctx, `SELECT m.tenant_id::text, u.id::text, u.mobile,
			CASE WHEN u.email_verified_at IS NOT NULL THEN coalesce(u.email, '') ELSE '' END
		FROM customer_memberships m JOIN customer_users u ON u.id = m.user_id
		WHERE m.role = ANY($1::text[]) ORDER BY m.tenant_id, m.user_id`, roles)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (notify.Watcher, error) {
		var w notify.Watcher
		err := r.Scan(&w.TenantID, &w.UserID, &w.Mobile, &w.Email)
		return w, err
	})
}
