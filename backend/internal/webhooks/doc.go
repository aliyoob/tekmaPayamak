// Package webhooks owns outbound customer webhooks: endpoint management,
// event fan-out, signed delivery with retries and replay.
//
// Wire format follows the Standard Webhooks specification
// (https://www.standardwebhooks.com): every request carries the headers
// webhook-id (the stable event id, identical across retries and replays so
// receivers can dedupe), webhook-timestamp (unix seconds) and
// webhook-signature ("v1,<base64 HMAC-SHA256>" over "id.timestamp.body",
// keyed by the base64 part of the endpoint's "whsec_…" secret). The body is
// the envelope {"type", "timestamp", "data"}.
//
// Flow: a module calls Service.Enqueue inside its business transaction; one
// webhook_deliveries row and one River job (queue jobs.QueueWebhooks) are
// inserted per subscribed, enabled endpoint of the tenant, so an event is
// never lost or sent for a rolled-back change. The delivery worker posts the
// payload; a non-2xx answer (redirects included) is retried on a schedule
// spanning about 72 hours (see DeliverWorker.NextRetry), after which the
// delivery is marked failed. Admins replay a delivery (Service.Replay),
// which starts a new attempt series with the same event id.
//
// Secrets are stored only encrypted (platform/secretbox) and returned in
// plaintext only by CreateEndpoint and RotateSecret. Outside dev/test the
// default HTTP client refuses private, loopback and other internal
// destinations after DNS resolution (SSRF guard).
//
// Owner: messaging session (see /CLAUDE.md ownership table).
package webhooks
