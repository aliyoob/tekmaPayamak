// Package notify sends what the platform says to people: one-time SMS
// codes (signup, login, password reset, KYC commitment), in-panel
// notifications of the customer portal with their SMS/email deliveries,
// and (later) operator alerts. System SMS go through messaging from an
// internal account (plan §5); in dev/test they are also kept in a dev
// outbox so codes can be read without a phone.
//
// Owner: portal session (see /CLAUDE.md ownership table).
package notify
