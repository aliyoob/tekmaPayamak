// Package smpp implements the direct operator/aggregator SMPP 3.4 adapter
// (providers.KindSMPP, providers.PlacementGateway: built only in
// cmd/smpp-gateway).
//
// Owner: smpp session (see /CLAUDE.md ownership table). Integration notes:
// docs/handoff/smpp.md.
//
// Layers:
//
//   - Wire codec: github.com/linxGnu/gosmpp/pdu marshals/unmarshals PDUs
//     and TLVs (pdus.go); deliver_sm is decoded by our own parser
//     (deliver.go) to keep the raw data_coding and tolerate bad UDHs.
//   - Sessions (session.go, bind.go): one supervised slot per bind (trx, or
//     a tx + rx pair for bindType tx_rx); dial + bind, pipelined requests
//     correlated by sequence number up to windowSize, enquire_link every
//     enquireLinkSeconds, rebind with exponential backoff and jitter.
//   - Adapter (adapter.go): Submit splits each body (platform/smsparts;
//     GSM-7 data_coding 0 unpacked, UCS-2 data_coding 8) per concatMode
//     (udh8, udh16, sar, payload), sends each recipient's segments in order
//     at the account's TPS (rateControl: token bucket, AIMD on
//     ESME_RTHROTTLED / ESME_RMSGQFUL with a pause), folds segment outcomes
//     into one RecipientResult per recipient (ProviderRef = first segment's
//     message_id) and stores the segment → message mapping before returning.
//   - Receipts and MO (inbound.go): receipts (TLVs or Appendix B text) are
//     applied per segment in the Store and aggregated with
//     providers.AggregateSegments; one StatusUpdate per aggregate change
//     goes to FactoryDeps.Sink. MO goes to Sink.HandleInbound (concatenated
//     parts are stored until complete). A deliver_sm is acknowledged only
//     once what it carries is durable; on a store or sink error it is
//     answered ESME_RX_T_APPN so the SMSC redelivers.
//   - Runtime (runtime.go, binder.go): factory registration, live adapters
//     of the process, and the gateway's loops (eager binds + submit queues,
//     bind status persistence, admin rebind requests, retention) plus the
//     GATEWAY_METRICS_ADDR handler.
//   - Store (store.go, pgstore.go): tables smpp_messages, smpp_segments,
//     smpp_mo_parts, smpp_bind_status, smpp_rebind_requests.
//
// Subpackages: smppapi serves api/admin/smpp.yaml (bind status, rebind) in
// cmd/api; smscsim is the SMSC simulator used by tests and cmd/smscsim.
package smpp
