package smpp

import (
	"context"
	"testing"
	"time"

	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

func TestPGStoreConformance(t *testing.T) {
	storeConformance(t, NewPGStore(dbtest.New(t)))
}

// TestPGEndToEnd runs the adapter against the simulator with the Postgres
// store: multi-segment receipts out of order, a sink outage, MO
// reassembly, and a long concatenated message refused halfway.
func TestPGEndToEnd(t *testing.T) {
	store := NewPGStore(dbtest.New(t))
	sim := startSim(t, smscsim.Config{
		DLRDelay: 20 * time.Millisecond, DLRJitter: 80 * time.Millisecond,
		DLRIntermediate: true, DLROutOfOrder: true, RedeliverAfter: 50 * time.Millisecond,
	})
	sink := &testSink{failNext: 3}
	a := newTestAdapter(t, sim, map[string]any{"concatMode": "sar", "binds": 2}, store, sink, fastOpts())
	waitBound(t, a)

	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: persianLong, Recipients: recipients(20, "")}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	for _, r := range res.Results {
		if r.Outcome != providers.OutcomeAccepted {
			t.Fatalf("%+v", r)
		}
	}
	eventually(t, 10*time.Second, "all delivered", func() bool {
		f := sink.final()
		for _, rc := range req.Recipients {
			if f[rc.MessageID] != providers.StatusDelivered {
				return false
			}
		}
		st := sim.Stats()
		return st.ReceiptsAcked == st.ReceiptsQueued
	})
	for _, rc := range req.Recipients {
		if st, err := store.ReportedStatus(context.Background(), a.accountID, rc.MessageID); err != nil || st != providers.StatusDelivered {
			t.Fatalf("reported %s %v", st, err)
		}
	}

	sim.InjectMO("tekma", "989121234567", "3000", persianLong)
	eventually(t, 5*time.Second, "MO", func() bool { return len(sink.Inbound()) == 1 })
	if m := sink.Inbound()[0]; m.Text != persianLong || m.From != "989121234567" {
		t.Fatalf("MO %+v", m)
	}

	// Bind status reaches the table cmd/api reads.
	rt := NewRuntime(store, testLog(t), nil, Options{})
	if err := store.SaveBindStatus(context.Background(), a.Statuses(rt.Instance(), time.Now().UTC())); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListBindStatus(context.Background(), a.accountID)
	if err != nil || len(rows) != 2 || rows[0].State != StateBound || rows[0].Accepted+rows[1].Accepted == 0 {
		t.Fatalf("bind rows %+v %v", rows, err)
	}
	_ = ids.NewString
}
