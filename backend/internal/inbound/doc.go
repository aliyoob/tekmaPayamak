// Package inbound collects mobile-originated (MO) messages: it polls pull
// providers (providers.InboundPuller) for every active inbound line
// (lines.Directory.ListInbound) with overlapping windows, splitting a
// window whenever the provider reports InboundPage.Truncated, accepts push
// deliveries (providers.EventSink.HandleInbound), dedupes on
// (line, ProviderRef), attributes each message to the line's tenant,
// handles the Persian opt-out command «لغو11» (an opt-out of that
// tenant's advertising) and notifies the tenant (inbound.received webhook).
//
// Owner: messaging session (see /CLAUDE.md ownership table).
package inbound
