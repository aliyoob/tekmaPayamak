package flowtest

import (
	"errors"
	"testing"
	"time"

	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

func TestDashboardAndExport(t *testing.T) {
	h := newHarness(t)
	tehran := time.FixedZone("IRST", 3*3600+1800)
	// 00:10 Tehran on a day is 20:40 UTC of the day before: the Tehran day
	// boundary, not UTC's, must split the days.
	now := time.Date(2026, 12, 3, 0, 10, 0, 0, tehran)
	h.clk.Set(now.Add(-2 * time.Hour)) // yesterday 22:10 Tehran
	y := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09351111111"}, Body: "دیروز"})
	h.clk.Set(now.Add(-5 * time.Minute)) // today 00:05 Tehran = 20:35 UTC of the day before
	td := h.send(messaging.SendInput{Recipients: []string{"09122222222", "09122222223", "09352222222"}, Body: "امروز"})
	if _, err := h.sandboxSend(messaging.SendInput{Recipients: []string{"09123333333"}}); err != nil {
		t.Fatal(err)
	}
	h.clk.Set(now.AddDate(0, 0, -40)) // outside the 30 days
	h.send(messaging.SendInput{Recipients: []string{"09124444444"}})
	h.clk.Set(now)
	// Outcomes: yesterday one delivered, one failed; today one delivered.
	set := func(id string, st providers.Status) {
		if _, err := h.pool.Exec(h.ctx, `UPDATE messages SET status = $2 WHERE id = $1`, id, string(st)); err != nil {
			t.Fatal(err)
		}
	}
	set(y.Messages[0].ID, providers.StatusDelivered)
	set(y.Messages[1].ID, providers.StatusUndelivered)
	set(td.Messages[0].ID, providers.StatusDelivered)

	d, err := h.msg.Dashboard(h.ctx, h.tenant.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Series) != messaging.DashboardDays || d.Series[len(d.Series)-1].Day.Format(time.DateOnly) != "2026-12-03" {
		t.Fatalf("series = %d days ending %v", len(d.Series), d.Series[len(d.Series)-1].Day)
	}
	if d.Today.Sent != 3 || d.Today.Delivered != 1 || d.Today.Pending != 2 || d.Today.Failed != 0 || d.Today.Cost != td.TotalPrice {
		t.Fatalf("today = %+v (price %d)", d.Today, td.TotalPrice)
	}
	if d.Yesterday.Sent != 2 || d.Yesterday.Delivered != 1 || d.Yesterday.Failed != 1 || d.Yesterday.Cost != y.TotalPrice {
		t.Fatalf("yesterday = %+v", d.Yesterday)
	}
	total := 0
	for _, s := range d.Series {
		total += s.Sent
	}
	if total != 5 {
		t.Fatalf("series total = %d (sandbox and older traffic must not count)", total)
	}
	ops := map[msisdn.Operator][2]int{}
	for _, o := range d.ByOperator {
		ops[o.Operator] = [2]int{o.Sent, o.Delivered}
	}
	if ops[msisdn.OperatorMCI] != [2]int{3, 2} || ops[msisdn.OperatorIrancell] != [2]int{2, 0} || len(ops) != 2 {
		t.Fatalf("by operator = %+v", d.ByOperator)
	}
	other := h.newTenant(devcore.TenantSpec{Name: "other"})
	if d, err := h.msg.Dashboard(h.ctx, other.ID, now); err != nil || d.Today.Sent != 0 || len(d.ByOperator) != 0 {
		t.Fatalf("other tenant = %+v, %v", d, err)
	}

	// Export: the tenant's messages only, newest first, filtered, bounded.
	var got []messaging.ExportRow
	collect := func(f messaging.MessageFilter, max int) {
		got = got[:0]
		if err := h.msg.ExportMessages(h.ctx, f, max, func(r messaging.ExportRow) error {
			got = append(got, r)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	collect(messaging.MessageFilter{TenantID: h.tenant.ID}, 100)
	if len(got) != 7 || got[len(got)-1].Text != "Hello" || !got[len(got)-1].CreatedAt.Equal(now.AddDate(0, 0, -40)) {
		t.Fatalf("export rows = %d (oldest last)", len(got))
	}
	live := true
	collect(messaging.MessageFilter{TenantID: h.tenant.ID, Live: &live, Status: providers.StatusDelivered}, 100)
	if len(got) != 2 || got[0].Text != "امروز" || got[1].Text != "دیروز" {
		t.Fatalf("delivered rows = %+v", got)
	}
	collect(messaging.MessageFilter{TenantID: h.tenant.ID}, 2)
	if len(got) != 2 {
		t.Fatalf("bounded export = %d rows", len(got))
	}
	collect(messaging.MessageFilter{TenantID: other.ID}, 100)
	if len(got) != 0 {
		t.Fatalf("other tenant export = %d rows", len(got))
	}
	stop := errors.New("stop")
	if err := h.msg.ExportMessages(h.ctx, messaging.MessageFilter{TenantID: h.tenant.ID}, 100,
		func(messaging.ExportRow) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("callback error = %v", err)
	}
	// OTP texts carry codes: exported without text.
	tpl := h.template("کد شما {0}")
	h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09125555555"}, TemplateID: tpl, Params: []string{"12345"}})
	collect(messaging.MessageFilter{TenantID: h.tenant.ID, Recipient: "09125555555"}, 10)
	if len(got) != 1 || got[0].Text != "" {
		t.Fatalf("otp export = %+v", got)
	}
}
