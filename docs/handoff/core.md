# core session — handoff

Status: in progress (step 1 of 4 done: admin auth, audit, Admin API skeleton).
The full version of this file is written at the end of the session.

## Ready

- `internal/iam`: admin users (argon2id), roles, TOTP (RFC 6238, secrets in secretbox),
  login challenges, sessions (HttpOnly cookie `tekma_admin_session`, CSRF header
  `X-CSRF-Token`), lockout, temporary passwords, `mustChangePassword`.
- `internal/audit`: append-only `audit_logs` (DB trigger refuses UPDATE/DELETE/TRUNCATE).
- `internal/adminapi`: generated strict server (`coreapi`, from `core.yaml`), request
  validation against the spec (kin-openapi), session/CSRF/RBAC gate, auth + admins +
  roles + audit-log operations.
- `cmd/api create-admin` / `cmd/api reset-admin-password` (bootstrap / break-glass).
