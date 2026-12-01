package smpp

import (
	"context"
	"errors"
	"testing"
	"time"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/providers"
)

func TestMemStoreConformance(t *testing.T) { storeConformance(t, NewMemStore()) }

// storeConformance is the behaviour every Store implements (MemStore here,
// PGStore in the integration test).
func storeConformance(t *testing.T, s Store) {
	ctx := context.Background()
	acc := ids.NewString()
	now := time.Now().UTC().Truncate(time.Microsecond)
	m1, m2, m3 := ids.NewString(), ids.NewString(), ids.NewString()
	sub := func(id string) providers.Status { return providers.StatusSubmitted }(m1)

	err := s.RecordSubmits(ctx, acc, []SubmittedMessage{
		{MessageID: m1, ProviderRef: "A1", MSISDN: "989121111111", Reported: sub, SubmittedAt: now, Segments: []SegmentRecord{
			{Seq: 1, SMSCID: "A1", Status: providers.StatusSubmitted},
			{Seq: 2, SMSCID: "B1", Status: providers.StatusSubmitted},
		}},
		{MessageID: m2, ProviderRef: "C1", MSISDN: "989122222222", Reported: providers.StatusAmbiguous, SubmittedAt: now, Segments: []SegmentRecord{
			{Seq: 1, SMSCID: "C1", Status: providers.StatusSubmitted},
			{Seq: 2, Status: providers.StatusAmbiguous},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	apply := func(ids []string, st providers.Status, raw string) ReceiptResult {
		t.Helper()
		r, err := s.ApplyReceipt(ctx, acc, ids, st, raw, now)
		if err != nil {
			t.Fatalf("apply %v %s: %v", ids, st, err)
		}
		return r
	}
	// First segment delivered: the message is only as far as its slowest segment.
	r := apply([]string{"A1"}, providers.StatusDelivered, "DELIVRD err:000")
	if r.MessageID != m1 || r.Status != providers.StatusSubmitted || r.Final || r.Report {
		t.Fatalf("after A1: %+v", r)
	}
	// Second segment (matched through an alternative id spelling): final.
	r = apply([]string{"nope", "B1"}, providers.StatusDelivered, "DELIVRD err:000")
	if r.Status != providers.StatusDelivered || !r.Final || !r.Report || r.ProviderRef != "A1" || r.MSISDN != "989121111111" || r.RawCode != "DELIVRD err:000" {
		t.Fatalf("after B1: %+v", r)
	}
	if err := s.MarkReported(ctx, acc, m1, providers.StatusSubmitted, providers.StatusDelivered); err != nil {
		t.Fatal(err)
	}
	if st, err := s.ReportedStatus(ctx, acc, m1); err != nil || st != providers.StatusDelivered {
		t.Fatalf("reported %s %v", st, err)
	}
	// A stale MarkReported does not move it back; a late intermediate
	// receipt changes nothing.
	_ = s.MarkReported(ctx, acc, m1, providers.StatusSubmitted, providers.StatusSentToOperator)
	if r = apply([]string{"A1"}, providers.StatusSentToOperator, "ENROUTE"); r.Status != providers.StatusDelivered || r.Report {
		t.Fatalf("late intermediate: %+v", r)
	}
	if st, _ := s.ReportedStatus(ctx, acc, m1); st != providers.StatusDelivered {
		t.Fatalf("reported moved back to %s", st)
	}
	// AMBIGUOUS message: the unanswered segment keeps it non-final, but the
	// accepted one's progress is reported (resolves AMBIGUOUS).
	if r = apply([]string{"C1"}, providers.StatusUndelivered, "UNDELIV err:001"); r.Status != providers.StatusSubmitted || !r.Report || r.Reported != providers.StatusAmbiguous {
		t.Fatalf("ambiguous message: %+v", r)
	}
	if _, err := s.ApplyReceipt(ctx, acc, []string{"zzz"}, providers.StatusDelivered, "", now); !errors.Is(err, ErrSegmentNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := s.ApplyReceipt(ctx, ids.NewString(), []string{"A1"}, providers.StatusDelivered, "", now); !errors.Is(err, ErrSegmentNotFound) {
		t.Fatalf("other account: %v", err)
	}
	if _, err := s.ReportedStatus(ctx, acc, ids.NewString()); !errors.Is(err, ErrSegmentNotFound) {
		t.Fatalf("unknown message: %v", err)
	}

	// An SMSC that reuses an id: the new message takes it over.
	if err := s.RecordSubmits(ctx, acc, []SubmittedMessage{{MessageID: m3, ProviderRef: "A1", MSISDN: "989123333333", Reported: sub, SubmittedAt: now,
		Segments: []SegmentRecord{{Seq: 1, SMSCID: "A1", Status: providers.StatusSubmitted}}}}); err != nil {
		t.Fatal(err)
	}
	if r = apply([]string{"A1"}, providers.StatusExpired, "EXPIRED"); r.MessageID != m3 || r.Status != providers.StatusExpired || !r.Report {
		t.Fatalf("reused id: %+v", r)
	}

	// MO parts.
	p := MOPart{Line: "3000", Source: "989121111111", Ref: 7, Total: 2, Coding: 8, ReceivedAt: now}
	p2 := p
	p2.Seq, p2.Data = 2, []byte{0, 'b'}
	if parts, complete, err := s.AddMOPart(ctx, acc, p2); err != nil || complete || parts != nil {
		t.Fatalf("part 2: %v %v %v", parts, complete, err)
	}
	if _, complete, _ := s.AddMOPart(ctx, acc, p2); complete {
		t.Fatal("a repeated part must not complete the message")
	}
	p1 := p
	p1.Seq, p1.Data = 1, []byte{0, 'a'}
	parts, complete, err := s.AddMOPart(ctx, acc, p1)
	if err != nil || !complete || len(parts) != 2 || parts[0].Seq != 1 || string(parts[1].Data) != "\x00b" {
		t.Fatalf("complete: %+v %v %v", parts, complete, err)
	}
	if err := s.DeleteMOParts(ctx, acc, p1); err != nil {
		t.Fatal(err)
	}
	if _, complete, _ := s.AddMOPart(ctx, acc, p1); complete {
		t.Fatal("parts not deleted")
	}

	// Bind status: rows of the same instance that disappeared are deleted.
	row := func(role string, idx int, inst string) BindStatus {
		return BindStatus{AccountID: acc, Role: role, Index: idx, Instance: inst, State: StateBound, StateSince: now,
			LastError: "read: EOF", LastErrorAt: now, SMSCSystem: "sim", WindowSize: 10, Submitted: 5, UpdatedAt: now}
	}
	if err := s.SaveBindStatus(ctx, []BindStatus{row("trx", 0, "g1"), row("trx", 1, "g1")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBindStatus(ctx, []BindStatus{row("trx", 0, "g1")}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListBindStatus(ctx, acc)
	if err != nil || len(rows) != 1 || rows[0] != row("trx", 0, "g1") {
		t.Fatalf("bind rows %+v %v", rows, err)
	}
	all, _ := s.ListBindStatus(ctx, "")
	if len(all) < 1 {
		t.Fatal("list all")
	}

	// Rebind requests.
	req := RebindRequest{AccountID: acc, RequestedAt: now, RequestedBy: "admin"}
	if err := s.RequestRebind(ctx, req); err != nil {
		t.Fatal(err)
	}
	newer := req
	newer.RequestedAt = now.Add(time.Second)
	if err := s.RequestRebind(ctx, newer); err != nil {
		t.Fatal(err)
	}
	if err := s.DoneRebind(ctx, req); err != nil { // stale: the refreshed one stays
		t.Fatal(err)
	}
	pend, _ := s.PendingRebinds(ctx)
	if len(pend) != 1 || !pend[0].RequestedAt.Equal(newer.RequestedAt) {
		t.Fatalf("pending %+v", pend)
	}
	if err := s.DoneRebind(ctx, pend[0]); err != nil {
		t.Fatal(err)
	}
	if pend, _ = s.PendingRebinds(ctx); len(pend) != 0 {
		t.Fatalf("pending %+v", pend)
	}

	// Retention.
	if err := s.Cleanup(ctx, now.Add(time.Second), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyReceipt(ctx, acc, []string{"B1"}, providers.StatusDelivered, "", now); !errors.Is(err, ErrSegmentNotFound) {
		t.Fatalf("after cleanup: %v", err)
	}
	if rows, _ := s.ListBindStatus(ctx, acc); len(rows) != 0 {
		t.Fatalf("bind rows after cleanup: %+v", rows)
	}
}
