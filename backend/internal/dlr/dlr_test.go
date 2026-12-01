package dlr

import (
	"testing"
	"time"
)

func TestNextPoll(t *testing.T) {
	sub := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if got := nextPoll(sub, 0, false, false); got != sub.Add(15*time.Second) {
		t.Fatalf("first poll = %v", got)
	}
	if got := nextPoll(sub, 8, false, false); got != sub.Add(48*time.Hour) {
		t.Fatalf("last scheduled poll = %v", got)
	}
	if got := nextPoll(sub, 9, false, false); got != sub.Add(ExpireAfter) {
		t.Fatalf("after the schedule = %v", got)
	}
	if got := nextPoll(sub, 0, true, false); got != sub.Add(5*time.Second) {
		t.Fatalf("otp first poll = %v", got)
	}
	if got := nextPoll(sub, 0, false, true); got != sub.Add(ExpireAfter) {
		t.Fatalf("push rows only expire: %v", got)
	}
	// Schedules are increasing and end before the expiry.
	for _, sched := range [][]time.Duration{NormalSchedule, FastSchedule} {
		for i := 1; i < len(sched); i++ {
			if sched[i] <= sched[i-1] {
				t.Fatalf("schedule not increasing at %d", i)
			}
		}
		if sched[len(sched)-1] >= ExpireAfter {
			t.Fatal("schedule passes the expiry")
		}
	}
}
