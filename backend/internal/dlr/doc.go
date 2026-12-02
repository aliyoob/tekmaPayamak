// Package dlr follows delivery reports: it polls pull providers
// (providers.DLRPuller, PishgamRayan) on the plan §5.1 schedule, applies
// pushed reports (providers.EventSink → River job) and expires messages
// that never got a final report after 72 hours. Status changes go through
// messaging.Service.ApplyProviderStatus, which applies a report only when
// it Supersedes the current status, so a polled and a pushed copy of the
// same report are harmless. StatusUpdate.NotFound three times in a row
// (PishgamRayan deliveryStatus 34) becomes UNKNOWN.
//
// Owner: messaging session (see /CLAUDE.md ownership table).
package dlr
