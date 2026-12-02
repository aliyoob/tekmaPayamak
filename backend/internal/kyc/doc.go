// Package kyc runs customer identity verification (docs/customer-panel-plan.md
// §4): level 1 (civil registry, Shahkar against the owner's mobile, postal
// code; automatic), level 2 (liveness or documents reviewed by an admin,
// plus the commitment letter signed with a one-time code), the company path
// (legal entity registry, signatory match) and the admin review queue.
// Owner: portal session (kyc agent).
//
// The tenant keeps the outcome (tenants.kyc_level, kyc_status, legal_name,
// economic_code, registered_address, postal_code; tenant.ApplyKYC enforces
// tenant.CheckStatusChange). This package keeps how it was reached:
// subjects, checks, consents, liveness sessions and reviews
// (migration *_kyc_init.sql).
//
// Inquiries go through the Inquirer contract (inquiry.go) like SMS
// providers: optional interfaces per inquiry, errors with a Class
// (temporary → retried with backoff and never a rejection; permanent →
// a Reason; review → manual queue). kyc/fake is the scriptable simulator
// for dev and test; real adapters (jibit, zibal) come in sprint 6 and are
// never built in dev or test.
//
// Privacy (§4.10): national codes, birth dates, postal codes, addresses and
// provider answers are encrypted with platform/secretbox; national codes
// are compared by a keyed hash (kyc_secrets.hash_key). Logs and audit
// entries carry only masked codes. Every inquiry is recorded with its cost
// (kyc_checks), answers are cached for 24 hours per input, and a person
// may try level 1 three times a day per account and per national code.
//
// Jobs: kyc.check (queue "kyc", cmd/worker) runs the inquiries of one
// submission; kyc.maintenance (daily) purges raw answers after 90 days.
package kyc
