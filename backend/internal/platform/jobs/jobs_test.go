package jobs

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"
)

type noopArgs struct{}

func (noopArgs) Kind() string { return "jobs_test_noop" }

type noopWorker struct{ river.WorkerDefaults[noopArgs] }

func (noopWorker) Work(context.Context, *river.Job[noopArgs]) error { return nil }

func TestWorkerConfig(t *testing.T) {
	pj := river.NewPeriodicJob(river.PeriodicInterval(time.Minute),
		func() (river.JobArgs, *river.InsertOpts) { return noopArgs{}, nil },
		&river.PeriodicJobOpts{ID: "noop"})
	tests := []struct {
		name         string
		opts         []WorkerOption
		wantSoftStop time.Duration
		wantPeriodic int
		wantNoLeader bool
	}{
		{name: "defaults", wantSoftStop: DefaultSoftStopTimeout},
		{name: "soft stop override", opts: []WorkerOption{WithSoftStopTimeout(90 * time.Second)}, wantSoftStop: 90 * time.Second},
		{name: "non-positive soft stop keeps default", opts: []WorkerOption{WithSoftStopTimeout(0)}, wantSoftStop: DefaultSoftStopTimeout},
		{name: "periodic jobs", opts: []WorkerOption{WithPeriodicJobs(pj)}, wantSoftStop: DefaultSoftStopTimeout, wantPeriodic: 1},
		{
			name:         "non-leader drops periodic jobs",
			opts:         []WorkerOption{WithPeriodicJobs(pj), WithLeaderElectionDisabled()},
			wantSoftStop: DefaultSoftStopTimeout, wantNoLeader: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := river.NewWorkers()
			river.AddWorker(w, noopWorker{})
			cfg := workerConfig(slog.New(slog.DiscardHandler), w, map[string]river.QueueConfig{QueueDefault: {MaxWorkers: 1}}, tt.opts...)
			if !cfg.SkipUnknownJobCheck {
				t.Error("SkipUnknownJobCheck = false; worker clients must accept kinds worked elsewhere")
			}
			if cfg.SoftStopTimeout != tt.wantSoftStop {
				t.Errorf("SoftStopTimeout = %s, want %s", cfg.SoftStopTimeout, tt.wantSoftStop)
			}
			if len(cfg.PeriodicJobs) != tt.wantPeriodic {
				t.Errorf("PeriodicJobs = %d, want %d", len(cfg.PeriodicJobs), tt.wantPeriodic)
			}
			if cfg.LeaderElectionDisabled != tt.wantNoLeader {
				t.Errorf("LeaderElectionDisabled = %v, want %v", cfg.LeaderElectionDisabled, tt.wantNoLeader)
			}
		})
	}
}

func TestValidateQueue(t *testing.T) {
	tests := []struct {
		name       string
		queue      string
		maxWorkers int
		wantErr    bool
	}{
		{"well-known queue", QueueOTP, 10, false},
		{"control queue", QueueControl, 2, false},
		{"submit queue with uuid", SubmitQueue("0192f5c4-7b1e-7c3a-9d2e-1f0a3b4c5d6e"), 4, false},
		{"empty name", "", 1, true},
		{"uppercase", "Bulk", 1, true},
		{"double separator", "a__b", 1, true},
		{"leading separator", "_a", 1, true},
		{"too long", strings.Repeat("a", 65), 1, true},
		{"zero workers", QueueBulk, 0, true},
		{"too many workers", QueueBulk, river.QueueNumWorkersMax + 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateQueue(tt.queue, tt.maxWorkers); (err != nil) != tt.wantErr {
				t.Fatalf("ValidateQueue(%q, %d) = %v, wantErr %v", tt.queue, tt.maxWorkers, err, tt.wantErr)
			}
		})
	}
}

func TestSubmitWorkers(t *testing.T) {
	for in, want := range map[int]int{0: DefaultSubmitWorkers, -3: DefaultSubmitWorkers, 1: 1, 7: 7, 100: 100, 5000: MaxSubmitWorkers} {
		if got := SubmitWorkers(in); got != want {
			t.Errorf("SubmitWorkers(%d) = %d, want %d", in, got, want)
		}
	}
}
