package model

import (
	"math"
	"testing"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
)

// collectArrivals runs sim with a draining tick every second and returns
// every task the source injected, in injection order. Coarse draining keeps
// the test's event count low while preserving each task's exact BornMs.
func collectArrivals(t *testing.T, sim *core.Simulation, q *TaskQueue, src *ArrivalSource, endMs int64) []Task {
	t.Helper()
	var got []Task
	final := endMs + 1
	step := int64(1000)
	var tick func(*core.Simulation)
	tick = func(*core.Simulation) {
		delivered, _, _ := q.DrainToTick(sim.Now())
		got = append(got, delivered...)
		now := sim.Now().Int64()
		if now >= final {
			return
		}
		next := now + step
		if next > final {
			next = final
		}
		sim.ScheduleAt(core.SimTime(next), tick)
	}
	first := step
	if final < first {
		first = final
	}
	sim.ScheduleAt(core.SimTime(first), tick)
	src.Start()
	sim.Run()
	return got
}

func statsOfGaps(t *testing.T, tasks []Task) (rate, cv float64) {
	t.Helper()
	if len(tasks) < 3 {
		t.Fatalf("got %d arrivals, want at least 3", len(tasks))
	}
	for i := 1; i < len(tasks); i++ {
		if tasks[i].BornMs < tasks[i-1].BornMs {
			t.Fatalf("arrival times not monotone: %d then %d", tasks[i-1].BornMs, tasks[i].BornMs)
		}
	}
	var sum float64
	gaps := make([]float64, 0, len(tasks)-1)
	for i := 1; i < len(tasks); i++ {
		gap := float64(tasks[i].BornMs - tasks[i-1].BornMs)
		gaps = append(gaps, gap)
		sum += gap
	}
	mean := sum / float64(len(gaps))
	var ss float64
	for _, gap := range gaps {
		d := gap - mean
		ss += d * d
	}
	sd := math.Sqrt(ss / float64(len(gaps)-1))
	return float64(len(tasks)) / float64(tasks[len(tasks)-1].BornMs+1), sd / mean
}

func TestPoissonArrivalRateAndCV(t *testing.T) {
	const (
		rate    = 0.02 // one arrival per 50 ms
		horizon = int64(200_000)
	)
	sim, err := core.NewSimulation(7, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewPoissonSource(sim, ArrivalConfig{Queue: q, EndMs: horizon, Name: "test"}, rate)
	tasks := collectArrivals(t, sim, q, src, horizon)

	if got := src.Count(); got != uint64(len(tasks)) {
		t.Fatalf("Count() = %d, drained %d", got, len(tasks))
	}
	gotRate, gotCV := statsOfGaps(t, tasks)
	if math.Abs(gotRate-rate)/rate > 0.04 {
		t.Errorf("realized rate = %.5f/ms, want %.5f (+/-4%%); n=%d", gotRate, rate, len(tasks))
	}
	if math.Abs(gotCV-1) > 0.08 {
		t.Errorf("inter-arrival CV = %.4f, want 1 (Poisson); n=%d", gotCV, len(tasks))
	}

	// A second run with the same seed must replay exactly.
	sim2, _ := core.NewSimulation(7, core.FIFOPolicy{})
	q2 := NewTaskQueue(sim2, TaskQueueConfig{Name: "in"})
	src2 := NewPoissonSource(sim2, ArrivalConfig{Queue: q2, EndMs: horizon, Name: "test"}, rate)
	tasks2 := collectArrivals(t, sim2, q2, src2, horizon)
	if len(tasks2) != len(tasks) {
		t.Fatalf("same seed produced %d arrivals, first run %d", len(tasks2), len(tasks))
	}
	for i := range tasks {
		if tasks2[i] != tasks[i] {
			t.Fatalf("same seed differs at arrival %d: %+v vs %+v", i, tasks[i], tasks2[i])
		}
	}
}

func TestRenewalArrivalRateAndCV(t *testing.T) {
	const horizon = int64(200_000)
	tests := []struct {
		name     string
		wantCV   float64
		wantRate float64
		dist     func(core.RNG) Renewal
	}{
		{
			name:     "deterministic 50ms",
			wantCV:   0,
			wantRate: 1.0 / 50.0,
			dist:     func(core.RNG) Renewal { return dists.NewDeterministic(50) },
		},
		{
			name:     "erlang k=4 mean 50ms",
			wantCV:   0.5,
			wantRate: 1.0 / 50.0,
			dist: func(rng core.RNG) Renewal {
				return dists.NewErlang(4, 4.0/50.0, rng)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sim, err := core.NewSimulation(11, core.FIFOPolicy{})
			if err != nil {
				t.Fatal(err)
			}
			q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
			src := NewRenewalSource(sim, ArrivalConfig{Queue: q, EndMs: horizon, Name: "renewal"}, tt.dist(sim.Substream("renewal.test")))
			tasks := collectArrivals(t, sim, q, src, horizon)
			gotRate, gotCV := statsOfGaps(t, tasks)
			if math.Abs(gotRate-tt.wantRate)/tt.wantRate > 0.04 {
				t.Errorf("realized rate = %.5f/ms, want %.5f (+/-4%%)", gotRate, tt.wantRate)
			}
			if math.Abs(gotCV-tt.wantCV) > 0.08 {
				t.Errorf("inter-arrival CV = %.4f, want %.4f", gotCV, tt.wantCV)
			}
		})
	}
}

// TestSubMillisecondMeanGapKeepsRate verifies the fractional carry: with a
// 0.4 ms mean gap, rounding each gap to an integer would either lose 60% of
// arrivals (round down) or inflate the rate 2.5x (round up to 1 ms). The
// carry instead realizes the requested 2.5 arrivals/ms.
func TestSubMillisecondMeanGapKeepsRate(t *testing.T) {
	const (
		horizon = int64(4_000)
		rate    = 2.5
	)
	sim, err := core.NewSimulation(3, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewRenewalSource(sim, ArrivalConfig{Queue: q, EndMs: horizon, Name: "subms"}, dists.NewDeterministic(0.4))
	tasks := collectArrivals(t, sim, q, src, horizon)

	want := rate * float64(horizon)
	got := float64(len(tasks))
	if math.Abs(got-want)/want > 0.001 {
		t.Fatalf("arrivals = %.0f over %d ms, want about %.0f (carry lost the fractional rate)", got, horizon, want)
	}
	if len(tasks) < 2 {
		t.Fatal("expected many arrivals")
	}
	if last := tasks[len(tasks)-1].BornMs; last < horizon-1 || last > horizon {
		t.Errorf("last arrival at %d, want horizon %d or the preceding millisecond", last, horizon)
	}
}

func TestReplayArrivals(t *testing.T) {
	const horizon = int64(1000)
	sim, err := core.NewSimulation(5, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewReplaySource(sim, ArrivalConfig{Queue: q, EndMs: horizon}, []int64{1000, 0, 5, 5, 10, 2000})
	tasks := collectArrivals(t, sim, q, src, horizon)

	wantTimes := []int64{0, 5, 5, 10, 1000}
	if len(tasks) != len(wantTimes) {
		t.Fatalf("got %d replayed arrivals, want %d: %+v", len(tasks), len(wantTimes), tasks)
	}
	for i, at := range wantTimes {
		if tasks[i].BornMs != at {
			t.Errorf("arrival %d BornMs = %d, want %d", i, tasks[i].BornMs, at)
		}
		if tasks[i].ID != uint64(i+1) {
			t.Errorf("arrival %d ID = %d, want %d", i, tasks[i].ID, i+1)
		}
		if tasks[i].Attempt != 1 {
			t.Errorf("arrival %d Attempt = %d, want 1", i, tasks[i].Attempt)
		}
	}
	if src.Count() != uint64(len(wantTimes)) {
		t.Errorf("Count() = %d, want %d", src.Count(), len(wantTimes))
	}
}

func TestArrivalSourceFirstID(t *testing.T) {
	sim, err := core.NewSimulation(1, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewPoissonSource(sim, ArrivalConfig{Queue: q, EndMs: 500, Name: "ids", FirstID: 100}, 0.05)
	tasks := collectArrivals(t, sim, q, src, 500)
	if len(tasks) == 0 {
		t.Fatal("expected arrivals")
	}
	for i, task := range tasks {
		if task.ID != uint64(100+i) {
			t.Fatalf("arrival %d ID = %d, want %d", i, task.ID, 100+i)
		}
	}
}

func TestArrivalSourceClass(t *testing.T) {
	sim, err := core.NewSimulation(1, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewReplaySource(sim, ArrivalConfig{
		Queue: q, EndMs: 10, Class: TaskWfSchedule,
	}, []int64{0, 5, 10})
	tasks := collectArrivals(t, sim, q, src, 10)
	if len(tasks) != 3 {
		t.Fatalf("got %d arrivals, want 3", len(tasks))
	}
	for i, task := range tasks {
		if task.Class != TaskWfSchedule {
			t.Fatalf("arrival %d Class = %d, want %d", i, int(task.Class), int(TaskWfSchedule))
		}
	}
}

func TestArrivalSourceRejectsInvalid(t *testing.T) {
	sim, _ := core.NewSimulation(1, core.FIFOPolicy{})
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	cases := []struct {
		name string
		fn   func()
	}{
		{"zero rate", func() { NewPoissonSource(sim, ArrivalConfig{Queue: q, EndMs: 1, Name: "x"}, 0) }},
		{"negative rate", func() { NewPoissonSource(sim, ArrivalConfig{Queue: q, EndMs: 1, Name: "x"}, -1) }},
		{"empty name", func() { NewPoissonSource(sim, ArrivalConfig{Queue: q, EndMs: 1}, 1) }},
		{"nil queue", func() { NewPoissonSource(sim, ArrivalConfig{EndMs: 1, Name: "x"}, 1) }},
		{"nil renewal", func() { NewRenewalSource(sim, ArrivalConfig{Queue: q, EndMs: 1, Name: "x"}, nil) }},
		{"negative replay", func() { NewReplaySource(sim, ArrivalConfig{Queue: q, EndMs: 1}, []int64{-1}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			tc.fn()
		})
	}
}

func TestArrivalSourceStartTwicePanics(t *testing.T) {
	sim, _ := core.NewSimulation(1, core.FIFOPolicy{})
	q := NewTaskQueue(sim, TaskQueueConfig{Name: "in"})
	src := NewReplaySource(sim, ArrivalConfig{Queue: q, EndMs: 10}, []int64{5})
	src.Start()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on second Start")
		}
	}()
	src.Start()
}
