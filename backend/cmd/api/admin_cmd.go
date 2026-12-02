package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/secretbox"
)

// adminCommand runs the create-admin / reset-admin-password bootstrap and
// break-glass commands. The temporary password is printed once to stdout;
// the new admin enrolls TOTP and must change it at first login.
func adminCommand(ctx context.Context, cmd string, args []string, cfg config.Config, log *slog.Logger) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	email := fs.String("email", "", "admin email (required)")
	name := fs.String("name", "", "display name (create-admin)")
	mobile := fs.String("mobile", "", "mobile number (create-admin, optional)")
	roles := fs.String("roles", string(iam.RoleSuperAdmin), "comma-separated roles (create-admin)")
	resetTOTP := fs.Bool("reset-totp", false, "also clear TOTP so it is enrolled again (reset-admin-password)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" {
		return errors.New("-email is required")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	box, err := secretbox.Parse(cfg.SecretboxKeys, cfg.SecretboxActiveKey)
	if err != nil {
		return err
	}
	svc := iam.NewService(pool, box, clock.System{}, log, iam.Config{})
	ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorSystem, Name: "cli:" + cmd})

	switch cmd {
	case "create-admin":
		if *name == "" {
			return errors.New("-name is required")
		}
		var rs []iam.Role
		for r := range strings.SplitSeq(*roles, ",") {
			if r = strings.TrimSpace(r); r != "" {
				rs = append(rs, iam.Role(r))
			}
		}
		a, tp, err := svc.CreateAdmin(ctx, iam.CreateAdminInput{Name: *name, Email: *email, Mobile: *mobile, Roles: rs}, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "admin created\n  id:                 %s\n  email:              %s\n  roles:              %v\n  temporary password: %s\n  expires at:         %s\nLog in with it, enroll TOTP and set a new password.\n",
			a.ID, a.Email, a.Roles, tp.Password, tp.ExpiresAt.Format("2006-01-02 15:04:05Z07:00"))
	case "reset-admin-password":
		a, err := svc.GetAdminByEmail(ctx, pool, *email)
		if err != nil {
			return fmt.Errorf("find admin %s: %w", *email, err)
		}
		tp, err := svc.ResetPassword(ctx, "", a.ID)
		if err != nil {
			return err
		}
		if *resetTOTP {
			if err := svc.ResetTOTP(ctx, "", a.ID); err != nil {
				return err
			}
		}
		fmt.Fprintf(os.Stdout, "password reset\n  email:              %s\n  temporary password: %s\n  expires at:         %s\n  totp reset:         %v\n",
			a.Email, tp.Password, tp.ExpiresAt.Format("2006-01-02 15:04:05Z07:00"), *resetTOTP)
	}
	return nil
}
