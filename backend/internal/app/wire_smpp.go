package app

import "context"

// wireSMPP registers the SMPP adapter kind in a.Providers with
// providers.PlacementGateway, in every process (so the kind is known
// everywhere; only the gateway's a.ProviderManager builds it, elsewhere
// Get returns providers.ErrWrongProcess). Owner: smpp session.
//
// Binds belong to the smpp-gateway process (a.Process ==
// ProcessSMPPGateway). The adapter opens them in the background after its
// factory returns and releases them in Close (providers.Closer), which
// a.ProviderManager calls on a Version change, on Invalidate and at
// shutdown (after the worker client stopped, before the pool closes).
// Adapters are built on a.ProviderManager.Get: messaging's reconciler (an
// a.AddBackground task) calls it for every active SMPP account when the
// gateway starts and after account changes, so binds open at boot without
// waiting for a submit.
//
// A multi-segment message (concatMode udh8/udh16/sar) is still one
// RecipientResult per recipient with ProviderRef = the first segment's
// message_id; the adapter keeps the segment-to-message mapping in its own
// *_smpp_* tables and sends FactoryDeps.Sink one aggregated StatusUpdate
// per recipient (see providers.RecipientResult and providers.EventSink).
//
// Push DLR/MO go to FactoryDeps.Sink, the forwarding proxy to messaging's
// a.EventSink (wireMessaging runs later; until New returns the proxy
// reports ErrEventSinkNotWired, so do not acknowledge the PDU and the SMSC
// redelivers). Register workers unconditionally; SMPP submit queues are
// declared by messaging for the gateway, and the gateway always works
// jobs.QueueControl, so its River client starts with zero SMPP accounts.
// Other long-lived resources close via a.OnClose. cmd/worker must run
// alongside the gateway: it is the River leader.
func (a *App) wireSMPP(ctx context.Context) error {
	_ = ctx
	return nil
}
