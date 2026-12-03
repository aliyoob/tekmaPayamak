package customers

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/tenant"
)

const testPassword = "Strong-Pass-1404!"

type testEnv struct {
	pool  *pgxpool.Pool
	clock *clock.Fake
	svc   *Service
	ns    *notify.Service
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	pool := dbtest.New(t)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	jc, err := jobs.NewInsertOnly(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	ns := notify.NewService(pool, jc, clk, nil, nil, notify.Config{DevOutbox: true, PortalOrigin: "http://portal.test"})
	svc := NewService(Deps{Pool: pool, Box: box, Clock: clk, Tenants: tenant.NewService(pool, clk, settings.NewStore(clk)), Messenger: ns},
		Config{PortalOrigin: "http://portal.test"})
	ns.SetDirectory(svc)
	return &testEnv{pool: pool, clock: clk, svc: svc, ns: ns}
}

func (e *testEnv) signup(t *testing.T, mobile string) Session {
	t.Helper()
	s, err := e.svc.Signup(context.Background(), SignupInput{Mobile: mobile, Name: "User " + mobile, Password: testPassword,
		AccountType: tenant.TypeIndividual, IP: "10.0.0.1", UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSessionLifetimes(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	s := e.signup(t, "09121110001")
	if s.Token == "" || s.TenantID == "" || s.Remember {
		t.Fatalf("session = %+v", s)
	}
	a, err := e.svc.Authenticate(ctx, s.Token)
	if err != nil || a.Principal.Role != RoleOwner || a.Principal.TenantID != s.TenantID || a.CSRFToken != s.CSRFToken {
		t.Fatalf("authenticate = %+v %v", a, err)
	}
	// 12h idle: a request after 11h slides it.
	e.clock.Advance(11 * time.Hour)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(11 * time.Hour)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatalf("slid session: %v", err)
	}
	e.clock.Advance(12*time.Hour + time.Second)
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("idle session: %v", err)
	}

	// Remember: 7 days idle, 30 days at most.
	res, err := e.svc.Login(ctx, "09121110001", testPassword, true, "10.0.0.1", "test")
	if err != nil || res.Next != NextDone || !res.Session.Remember {
		t.Fatalf("login = %+v %v", res, err)
	}
	tok := res.Session.Token
	for range 4 {
		e.clock.Advance(6 * 24 * time.Hour)
		if _, err := e.svc.Authenticate(ctx, tok); err != nil {
			t.Fatalf("remember session: %v", err)
		}
	}
	e.clock.Advance(6 * 24 * time.Hour) // day 30
	if _, err := e.svc.Authenticate(ctx, tok); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("session past its absolute end: %v", err)
	}
	if _, err := e.svc.Authenticate(ctx, "garbage"); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("garbage token: %v", err)
	}
}

func TestLoginLockExpires(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	e.signup(t, "09121110002")
	for range 5 {
		if _, err := e.svc.Login(ctx, "09121110002", "wrong-pass-1", false, "", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong password: %v", err)
		}
	}
	var rl *RateLimitError
	if _, err := e.svc.Login(ctx, "09121110002", testPassword, false, "", ""); !errors.As(err, &rl) || rl.RetryAfter != 15*time.Minute {
		t.Fatalf("locked: %v", err)
	}
	e.clock.Advance(15 * time.Minute)
	if res, err := e.svc.Login(ctx, "09121110002", testPassword, false, "", ""); err != nil || res.Next != NextDone {
		t.Fatalf("after the lock: %+v %v", res, err)
	}
	// An unknown mobile is throttled the same way, in memory.
	for range 5 {
		if _, err := e.svc.Login(ctx, "09121119999", "wrong-pass-1", false, "", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("unknown: %v", err)
		}
	}
	if _, err := e.svc.Login(ctx, "09121119999", "wrong-pass-1", false, "", ""); !errors.As(err, &rl) {
		t.Fatalf("unknown mobile not throttled: %v", err)
	}
}

func TestTOTPChallengeExpiresAndLocks(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	s := e.signup(t, "09121110003")
	en, err := e.svc.SetupTOTP(ctx, s.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ConfirmTOTP(ctx, s.UserID, totpCode(t, en.Secret, e.clock.Now())); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Login(ctx, "09121110003", testPassword, false, "", "")
	if err != nil || res.Next != NextTOTP {
		t.Fatalf("login = %+v %v", res, err)
	}
	e.clock.Advance(5*time.Minute + time.Second)
	if _, err := e.svc.VerifyTOTPLogin(ctx, res.ChallengeID, totpCode(t, en.Secret, e.clock.Now()), "", ""); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("expired challenge: %v", err)
	}
	// Five wrong codes lock the user (and the challenge).
	res, _ = e.svc.Login(ctx, "09121110003", testPassword, false, "", "")
	for range 5 {
		if _, err := e.svc.VerifyTOTPLogin(ctx, res.ChallengeID, "000000", "", ""); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	var rl *RateLimitError
	if _, err := e.svc.VerifyTOTPLogin(ctx, res.ChallengeID, totpCode(t, en.Secret, e.clock.Now()), "", ""); !errors.As(err, &rl) {
		t.Fatalf("locked: %v", err)
	}
}

func TestSignupIsAtomicPerMobile(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.svc.Signup(ctx, SignupInput{Mobile: "09121110004", Name: "Racer", Password: testPassword,
				AccountType: tenant.TypeCompany})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrMobileRegistered):
			t.Fatalf("signup: %v", err)
		}
	}
	var tenants int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE contact_mobile = '989121110004'`).Scan(&tenants); err != nil {
		t.Fatal(err)
	}
	if ok != 1 || tenants != 1 {
		t.Fatalf("%d signups succeeded, %d accounts created", ok, tenants)
	}
	if _, err := e.svc.Signup(ctx, SignupInput{Mobile: "09121110005", Name: "X", Password: testPassword, AccountType: tenant.TypeIndividual}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short name: %v", err)
	}
}

func TestInvitationsAndMembers(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	owner := e.signup(t, "09121110010")
	guest := e.signup(t, "09121110011")
	octx := asCustomer(ctx, owner.UserID, "Owner", owner.TenantID)

	inv, err := e.svc.CreateInvitation(octx, owner.TenantID, owner.UserID, "09121110011", RoleFinance)
	if err != nil {
		t.Fatal(err)
	}
	// Expired after 7 days; a new invitation replaces it.
	e.clock.Advance(7*24*time.Hour + time.Second)
	if _, err := e.svc.AcceptInvitation(ctx, guest.UserID, guest.ID, inv.ID); !errors.Is(err, ErrInvitationExpired) {
		t.Fatalf("expired: %v", err)
	}
	if list, _ := e.svc.ListInvitations(ctx, owner.TenantID); len(list) != 0 {
		t.Fatalf("expired listed: %v", list)
	}
	inv2, err := e.svc.CreateInvitation(octx, owner.TenantID, owner.UserID, "09121110011", RoleFinance)
	if err != nil {
		t.Fatalf("re-invite: %v", err)
	}
	// The guest's first session idled out meanwhile; log in again.
	res, err := e.svc.Login(ctx, "09121110011", testPassword, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	guest = res.Session
	tid, err := e.svc.AcceptInvitation(ctx, guest.UserID, guest.ID, inv2.ID)
	if err != nil || tid != owner.TenantID {
		t.Fatalf("accept = %s %v", tid, err)
	}
	a, err := e.svc.Authenticate(ctx, guest.Token)
	if err != nil || a.Principal.TenantID != owner.TenantID || a.Principal.Role != RoleFinance {
		t.Fatalf("guest session = %+v %v", a, err)
	}
	// Money notifications reach the finance member and the owner; KYC
	// notifications only the owner.
	money, err := e.svc.Recipients(ctx, e.pool, owner.TenantID, "", notify.KindTopupApproved)
	if err != nil || len(money) != 2 {
		t.Fatalf("money recipients = %v %v", money, err)
	}
	kyc, _ := e.svc.Recipients(ctx, e.pool, owner.TenantID, "", notify.KindKYCVerified)
	if len(kyc) != 1 || kyc[0].UserID != owner.UserID {
		t.Fatalf("kyc recipients = %v", kyc)
	}
	// The team managers were told.
	var told int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE tenant_id = $1 AND kind = 'invitation'`, owner.TenantID).Scan(&told); err != nil || told != 1 {
		t.Fatalf("invitation notifications = %d %v", told, err)
	}
	// Removal ends the member's session in that account only.
	other, err := e.svc.Login(ctx, "09121110011", testPassword, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SwitchAccount(ctx, guest.UserID, other.Session.ID, guest.TenantID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveMember(octx, owner.TenantID, guest.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, guest.Token); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("session in the left account: %v", err)
	}
	if _, err := e.svc.Authenticate(ctx, other.Session.Token); err != nil {
		t.Fatalf("session in the own account: %v", err)
	}
	if err := e.svc.RemoveMember(octx, owner.TenantID, owner.UserID); !errors.Is(err, ErrOwnerImmutable) {
		t.Fatalf("remove owner: %v", err)
	}
	// Exactly one owner per account, also at the database.
	if _, err := e.pool.Exec(ctx, `INSERT INTO customer_memberships (tenant_id, user_id, role, created_at, updated_at)
		VALUES ($1, $2, 'owner', now(), now())`, owner.TenantID, guest.UserID); err == nil {
		t.Fatal("second owner inserted")
	}
}

func TestEmailVerificationExpires(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	s := e.signup(t, "09121110020")
	if _, err := e.svc.UpdateProfile(ctx, s.UserID, nil, EmailChange{Set: true, Value: "a@b.ir"}); err != nil {
		t.Fatal(err)
	}
	items, err := e.ns.DevOutbox(ctx, "a@b.ir", 1)
	if err != nil || len(items) != 1 {
		t.Fatalf("outbox = %v %v", items, err)
	}
	tok := linkToken(t, items[0].Body)
	e.clock.Advance(24*time.Hour + time.Second)
	if err := e.svc.VerifyEmail(ctx, tok); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expired token: %v", err)
	}
	if err := e.svc.ResendEmailVerification(ctx, s.UserID); err != nil {
		t.Fatal(err)
	}
	items, _ = e.ns.DevOutbox(ctx, "a@b.ir", 1)
	tok = linkToken(t, items[0].Body)
	// A changed address invalidates the link.
	if _, err := e.svc.UpdateProfile(ctx, s.UserID, nil, EmailChange{Set: true, Value: "c@d.ir"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.VerifyEmail(ctx, tok); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("token of an old address: %v", err)
	}
}

func totpCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	c, err := iam.TOTPCode(secret, iam.TOTPStep(at))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// linkToken returns the token of the verification link in an email body.
func linkToken(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, "token=")
	if !ok {
		t.Fatalf("no link in %q", body)
	}
	tok, _, _ := strings.Cut(rest, "\n")
	return tok
}

// failingCreator creates the account in the signup's transaction and then
// fails, as a later step of signup could.
type failingCreator struct{ inner TenantCreator }

func (f failingCreator) CreateTx(ctx context.Context, tx pgx.Tx, in tenant.CreateInput) (tenant.Record, error) {
	if _, err := f.inner.CreateTx(ctx, tx, in); err != nil {
		return tenant.Record{}, err
	}
	return tenant.Record{}, errors.New("boom")
}

func TestSignupRollsBackTogether(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	svc := NewService(Deps{Pool: e.pool, Clock: e.clock, Tenants: failingCreator{inner: tenant.NewService(e.pool, e.clock, settings.NewStore(e.clock))}},
		Config{})
	if _, err := svc.Signup(ctx, SignupInput{Mobile: "09121110030", Name: "Rollback", Password: testPassword,
		AccountType: tenant.TypeIndividual}); err == nil {
		t.Fatal("signup succeeded")
	}
	var users, tenants, audits int
	if err := e.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM customer_users), (SELECT count(*) FROM tenants),
		(SELECT count(*) FROM audit_logs WHERE action = 'tenant.create')`).Scan(&users, &tenants, &audits); err != nil {
		t.Fatal(err)
	}
	if users != 0 || tenants != 0 || audits != 0 {
		t.Fatalf("left %d users, %d accounts, %d audit entries", users, tenants, audits)
	}
}
