// Package flowtest holds the integration tests of the messaging pipeline
// (intake → submit → DLR → webhooks, failover, AMBIGUOUS, inbound) against
// a real database, devcore stand-ins and the fake provider. Jobs are
// driven by hand with a fake clock, so every path is deterministic. It has
// no non-test code.
package flowtest
