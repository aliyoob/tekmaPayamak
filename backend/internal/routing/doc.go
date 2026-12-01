// Package routing chooses the provider accounts a message may be sent
// through, in preference order, and keeps the circuit breakers that steer
// traffic away from failing accounts.
//
// Capability source (ADR 0001 §5, providers.SMSProvider): routing never
// builds an adapter and never reads live Capabilities, so it works in every
// process (intake in cmd/api plans SMPP routes although SMPP adapters only
// exist in cmd/smpp-gateway). It picks candidates only from
//
//   - the sender line's lines.Line.ProviderAccountIDs (the only accounts a
//     message may ever use), reordered or restricted by the first matching
//     admin routing rule (routing_rules);
//   - the account's stored status and kind (no SMS on KindPishgamSmart);
//   - the template's provider refs (templates.Directory.ProviderRef) for
//     template sends, unless rendered text may be sent instead;
//   - circuit state (routing_circuits, shared by every process, mirrored to
//     provideraccounts.Store.RecordCircuit for the account scope).
//
// The submit worker (package messaging) reacts to providers.Error
// Class/Scope: it trips breakers through Circuits and asks the Planner for
// the next candidate when it fails over.
//
// Owner: messaging session (see /CLAUDE.md ownership table).
package routing
