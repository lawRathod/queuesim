package model

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
)

func newSim(t *testing.T) *core.Simulation {
	t.Helper()
	s, err := core.NewSimulation(42, core.FIFOPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProcessorFixedService(t *testing.T) {
	sim := newSim(t)
	out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 1, ServiceMs: 5})
	p.AddOutput(out, nil)

	p.Enqueue([]Task{{ID: 1, Attempt: 1}, {ID: 2, Attempt: 1}})
	p.Tick(sim.Now())

	// Before service completes, in-flight is budget-limited to 1.
	if p.InFlight() != 1 {
		t.Fatalf("InFlight=%d want 1", p.InFlight())
	}
	if p.InputLen() != 1 {
		t.Fatalf("InputLen=%d want 1 (second task buffered)", p.InputLen())
	}
	if p.Served() != 0 {
		t.Fatalf("Served=%d want 0 yet", p.Served())
	}

	sim.Advance(6) // service of task 1 completes at t=5

	if p.Served() != 1 {
		t.Fatalf("Served=%d want 1", p.Served())
	}
	delivered, _, _ := out.DrainToTick(sim.Now())
	if len(delivered) != 1 || delivered[0].ID != 1 {
		t.Fatalf("delivered=%v want [1]", delivered)
	}

	// Processor now schedules the second task.
	p.Tick(sim.Now())
	if p.InFlight() != 1 {
		t.Fatalf("InFlight=%d want 1 (task 2 in flight)", p.InFlight())
	}
}

func TestProcessorExponentialService(t *testing.T) {
	sim := newSim(t)
	out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
	rate := 1.0
	src := dists.FuncSource(func() float64 { return 0.5 }) // -ln(0.5)=ln2 ~ 0.693
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 0, ServiceRate: rate, ServiceSrc: src})
	p.AddOutput(out, nil)
	p.Enqueue([]Task{{ID: 1, Attempt: 1}})
	p.Tick(sim.Now())
	// service ~ ln2 ticks => round -> 1 tick.
	sim.Advance(2)
	if p.Served() != 1 {
		t.Fatalf("Served=%d want 1", p.Served())
	}
	delivered, _, _ := out.DrainToTick(sim.Now())
	if len(delivered) != 1 {
		t.Fatal("no delivery")
	}
}

func TestProcessorDropViaNetwork(t *testing.T) {
	sim := newSim(t)
	out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
	dropSrc := dists.FuncSource(func() float64 { return 0.1 }) // < DropRate 0.5 => always drop
	nw := NewNetwork(sim, NetworkConfig{Name: "link", DelayMs: 1, DropRate: 0.5, LinkSrc: dropSrc})
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 0, ServiceMs: 0})
	p.AddOutput(out, nw)
	p.Enqueue([]Task{{ID: 1, Attempt: 1}})
	p.Tick(sim.Now())
	sim.Advance(1)
	if p.Served() != 1 {
		t.Fatalf("Served=%d want 1 (service completed)", p.Served())
	}
	if p.Dropped() != 1 {
		t.Fatalf("Dropped=%d want 1 (network dropped)", p.Dropped())
	}
	if nw.Dropped() != 1 {
		t.Fatalf("network Dropped=%d want 1", nw.Dropped())
	}
	if out.Len() != 0 {
		t.Fatal("dropped task must not reach output")
	}
}

func TestProcessorBudgetCapsInFlight(t *testing.T) {
	sim := newSim(t)
	out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 2, ServiceMs: 100})
	p.AddOutput(out, nil)
	// Enqueue 5 tasks; a single Tick should only start 2.
	p.Enqueue([]Task{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}})
	p.Tick(sim.Now())
	if p.InFlight() != 2 {
		t.Fatalf("InFlight=%d want 2 (budget)", p.InFlight())
	}
	if p.InputLen() != 3 {
		t.Fatalf("InputLen=%d want 3", p.InputLen())
	}
}

// TestProcessorCapacityBlocksAtEnqueue checks that Capacity bounds input plus
// in-flight at delivery time: later tasks are counted and dropped without
// running completion hooks or reaching an output edge. A blocked task frees
// no capacity, and a freed service slot admits the next delivery.
func TestProcessorCapacityBlocksAtEnqueue(t *testing.T) {
	sim := newSim(t)
	out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 1, ServiceMs: 100, Capacity: 2})
	p.AddOutput(out, nil)
	var completed []uint64
	p.OnComplete(func(task Task, at core.SimTime) {
		completed = append(completed, task.ID)
	})

	p.Enqueue([]Task{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}})
	if p.InputLen() != 2 || p.Blocked() != 3 {
		t.Fatalf("input=%d blocked=%d, want input 2 blocked 3", p.InputLen(), p.Blocked())
	}
	p.Tick(sim.Now())
	if p.InFlight() != 1 || p.InputLen() != 1 {
		t.Fatalf("inflight=%d input=%d, want 1 and 1", p.InFlight(), p.InputLen())
	}
	// The station is full while one task is in service and one waits.
	p.Enqueue([]Task{{ID: 6}})
	if p.Blocked() != 4 || p.InputLen() != 1 {
		t.Fatalf("blocked=%d input=%d, want blocked 4 input 1", p.Blocked(), p.InputLen())
	}

	sim.Advance(101)
	delivered, _, _ := out.DrainToTick(sim.Now())
	if len(delivered) != 1 || delivered[0].ID != 1 {
		t.Fatalf("delivered=%v, want [1]", delivered)
	}
	if p.Blocked() != 4 {
		t.Fatalf("blocked=%d want 4 (blocked tasks do not free capacity)", p.Blocked())
	}

	sim.Advance(100)
	delivered, _, _ = out.DrainToTick(sim.Now())
	if len(delivered) != 1 || delivered[0].ID != 2 {
		t.Fatalf("delivered=%v, want [2]", delivered)
	}
	if len(completed) != 2 || completed[0] != 1 || completed[1] != 2 {
		t.Fatalf("completed=%v, want [1 2] (blocked tasks run no hooks)", completed)
	}

	// An empty station admits the next delivery again.
	p.Enqueue([]Task{{ID: 7}})
	if p.Blocked() != 4 || p.InputLen() != 1 {
		t.Fatalf("blocked=%d input=%d, want blocked 4 input 1", p.Blocked(), p.InputLen())
	}
}

func TestProcessorCapacityZeroIsUnbounded(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 1, ServiceMs: 100})
	tasks := make([]Task, 10)
	for i := range tasks {
		tasks[i].ID = uint64(i + 1)
	}
	p.Enqueue(tasks)
	if p.InputLen() != len(tasks) || p.Blocked() != 0 {
		t.Fatalf("input=%d blocked=%d, want %d and 0", p.InputLen(), p.Blocked(), len(tasks))
	}
}

func TestProcessorDeterminism(t *testing.T) {
	run := func() []uint64 {
		sim := newSim(t)
		out := NewTaskQueue(sim, TaskQueueConfig{Name: "out"})
		p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 1, ServiceMs: 3})
		p.AddOutput(out, nil)
		p.Enqueue([]Task{{ID: 1}, {ID: 2}, {ID: 3}})
		var served []uint64
		for sim.Now().Int64() < 20 {
			p.Tick(sim.Now())
			sim.Advance(1)
		}
		// Collect service order via completions.
		served = append(served, p.Served())
		return served
	}
	a := run()
	b := run()
	if len(a) != len(b) {
		t.Fatalf("length mismatch")
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("determinism violation")
		}
	}
}

func TestProcessorArriveHookSeesAdmission(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 1, ServiceMs: 100, Capacity: 2})
	type arrival struct {
		id       uint64
		at       int64
		admitted bool
	}
	var seen []arrival
	p.OnArrive(func(task Task, at core.SimTime, admitted bool) {
		seen = append(seen, arrival{task.ID, at.Int64(), admitted})
	})
	p.Enqueue([]Task{{ID: 1}, {ID: 2}, {ID: 3}})
	p.Tick(sim.Now())
	sim.Advance(101)
	p.Enqueue([]Task{{ID: 4}})

	want := []arrival{{1, 0, true}, {2, 0, true}, {3, 0, false}, {4, 101, true}}
	if len(seen) != len(want) {
		t.Fatalf("OnArrive calls = %+v, want %+v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("OnArrive calls = %+v, want %+v", seen, want)
		}
	}
}

func TestProcessorCompletionHook(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{Name: "svc", Budget: 2, ServiceMs: 5})
	if p.Budget() != 2 {
		t.Fatalf("Budget=%d want 2", p.Budget())
	}
	var ids []uint64
	var at []int64
	p.OnComplete(func(task Task, completed core.SimTime) {
		ids = append(ids, task.ID)
		at = append(at, completed.Int64())
	})
	p.Enqueue([]Task{{ID: 7, Attempt: 1, BornMs: 1}, {ID: 8, Attempt: 1, BornMs: 2}})
	p.Tick(sim.Now())
	sim.Advance(6) // both complete at t=5
	if len(ids) != 2 || ids[0] != 7 || ids[1] != 8 {
		t.Fatalf("completion ids = %v, want [7 8]", ids)
	}
	if len(at) != 2 || at[0] != 5 || at[1] != 5 {
		t.Fatalf("completion times = %v, want [5 5]", at)
	}
}

func TestProcessorClassServiceFixed(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{
		Name: "svc", Budget: 1, ServiceMs: 100,
		ClassService: map[TaskClass]ClassService{
			TaskActivity:   {ServiceMs: 5},
			TaskWfSchedule: {ServiceMs: 20},
		},
	})
	var completed []int64
	p.OnComplete(func(_ Task, at core.SimTime) {
		completed = append(completed, at.Int64())
	})
	p.Enqueue([]Task{
		{ID: 1, Class: TaskActivity},
		{ID: 2, Class: TaskWfSchedule},
		{ID: 3, Class: TaskWfComplete}, // no entry: processor default
	})
	p.Tick(sim.Now())
	sim.Advance(200)

	want := []int64{5, 25, 125}
	if len(completed) != len(want) {
		t.Fatalf("completion times = %v, want %v", completed, want)
	}
	for i := range want {
		if completed[i] != want[i] {
			t.Fatalf("completion times = %v, want %v", completed, want)
		}
	}
}

func TestProcessorClassServiceExponentialMeans(t *testing.T) {
	const (
		services = 100_000
		mean0    = 50.0
		mean1    = 200.0
	)
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{
		Name: "svc", Budget: 1,
		ClassService: map[TaskClass]ClassService{
			TaskActivity:   {ServiceRate: 1 / mean0},
			TaskWfSchedule: {ServiceRate: 1 / mean1},
		},
		ServiceSrc: sim.Substream("test.classes.service"),
	})
	sums := map[TaskClass]float64{}
	counts := map[TaskClass]int{}
	var last int64
	p.OnComplete(func(task Task, at core.SimTime) {
		// Budget 1 starts each service at the previous completion, so the
		// completion delta is this task's sampled service time.
		sums[task.Class] += float64(at.Int64() - last)
		counts[task.Class]++
		last = at.Int64()
	})
	tasks := make([]Task, 0, 2*services)
	for i := 0; i < services; i++ {
		tasks = append(tasks,
			Task{ID: uint64(2*i + 1), Class: TaskActivity},
			Task{ID: uint64(2*i + 2), Class: TaskWfSchedule},
		)
	}
	p.Enqueue(tasks)
	p.Tick(sim.Now())
	sim.Run()

	want := map[TaskClass]float64{TaskActivity: mean0, TaskWfSchedule: mean1}
	for class, mean := range want {
		if counts[class] != services {
			t.Fatalf("class %d completed %d services, want %d", int(class), counts[class], services)
		}
		got := sums[class] / float64(counts[class])
		t.Logf("class %d mean service = %.4f ms over %d services (want %.1f)", int(class), got, services, mean)
		if math.Abs(got-mean)/mean > 0.02 {
			t.Errorf("class %d mean service = %.3f ms, want %.1f ± 2%%", int(class), got, mean)
		}
	}
}

// fixedServiceDist is a deterministic ServiceDist for unit tests.
type fixedServiceDist float64

func (d fixedServiceDist) Sample() float64 { return float64(d) }

// TestProcessorServiceDistPrecedenceAndRounding checks that ServiceDist beats
// ServiceRate and ServiceMs in both the processor defaults and a class entry,
// that a class entry's own rate beats the processor's distribution, and that
// each sample rounds to the nearest millisecond.
func TestProcessorServiceDistPrecedenceAndRounding(t *testing.T) {
	draws := 0
	src := dists.FuncSource(func() float64 {
		draws++
		return 0.5 // -ln(0.5) = 0.693 ms at rate 1
	})
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{
		Name: "svc", Budget: 1,
		ServiceMs: 1000, ServiceRate: 0.1, ServiceSrc: src,
		ServiceDist: fixedServiceDist(7.4),
		ClassService: map[TaskClass]ClassService{
			TaskActivity:   {ServiceMs: 1000, ServiceRate: 0.1, ServiceDist: fixedServiceDist(2.6)},
			TaskWfSchedule: {ServiceMs: 1000, ServiceRate: 1},
		},
	})
	var completed []int64
	p.OnComplete(func(_ Task, at core.SimTime) {
		completed = append(completed, at.Int64())
	})
	p.Enqueue([]Task{
		{ID: 1, Class: TaskActivity},
		{ID: 2, Class: TaskWfSchedule},
		{ID: 3, Class: TaskWfComplete}, // no entry: processor default dist
	})
	p.Tick(sim.Now())
	sim.Advance(20)

	// 3 ms (class dist), then 1 ms (class rate), then 7 ms (default dist).
	want := []int64{3, 4, 11}
	if len(completed) != len(want) {
		t.Fatalf("completion times = %v, want %v", completed, want)
	}
	for i := range want {
		if completed[i] != want[i] {
			t.Fatalf("completion times = %v, want %v", completed, want)
		}
	}
	if draws != 1 {
		t.Fatalf("drew %d exponential samples, want 1 (only the class rate)", draws)
	}
}

func TestProcessorServiceDistInvalidSamplePanics(t *testing.T) {
	tests := []struct {
		name   string
		sample float64
	}{
		{name: "NaN", sample: math.NaN()},
		{name: "positive infinity", sample: math.Inf(1)},
		{name: "negative infinity", sample: math.Inf(-1)},
		{name: "negative", sample: -0.1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sim := newSim(t)
			p := NewProcessor(sim, ProcessorConfig{
				Name: "svc", Budget: 1, ServiceDist: fixedServiceDist(tt.sample),
			})
			p.Enqueue([]Task{{ID: 1}})
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("expected panic")
				}
				if msg := fmt.Sprint(r); !strings.Contains(msg, "processor svc") {
					t.Fatalf("panic %q does not name the processor", msg)
				}
			}()
			p.Tick(sim.Now())
		})
	}
}

// TestProcessorNoClassServiceKeepsDraws pins the pre-ClassService behavior:
// one exponential draw per service in dispatch order, with the same inverse
// CDF and rounding.
func TestProcessorNoClassServiceKeepsDraws(t *testing.T) {
	draws := []float64{0.5, 0.25, 0.75}
	drawn := 0
	src := dists.FuncSource(func() float64 {
		v := draws[drawn]
		drawn++
		return v
	})
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{
		Name: "svc", Budget: 1, ServiceRate: 0.1, ServiceSrc: src,
	})
	var completed []int64
	p.OnComplete(func(_ Task, at core.SimTime) {
		completed = append(completed, at.Int64())
	})
	p.Enqueue([]Task{{ID: 1}, {ID: 2}, {ID: 3}})
	p.Tick(sim.Now())
	sim.Advance(100)

	// round(-ln(1-u)/0.1) = 7, 3, 14 ticks.
	want := []int64{7, 10, 24}
	if len(completed) != len(want) {
		t.Fatalf("completion times = %v, want %v", completed, want)
	}
	for i := range want {
		if completed[i] != want[i] {
			t.Fatalf("completion times = %v, want %v", completed, want)
		}
	}
	if drawn != len(draws) {
		t.Fatalf("drew %d service samples, want %d", drawn, len(draws))
	}
}

func TestProcessorPanics(t *testing.T) {
	sim := newSim(t)
	tests := []struct {
		name string
		cfg  ProcessorConfig
	}{
		{name: "empty name", cfg: ProcessorConfig{Name: ""}},
		{name: "negative budget", cfg: ProcessorConfig{Name: "x", Budget: -1}},
		{name: "negative capacity", cfg: ProcessorConfig{Name: "x", Capacity: -1}},
		{name: "negative service", cfg: ProcessorConfig{Name: "x", ServiceMs: -1}},
		{name: "rate without source", cfg: ProcessorConfig{Name: "x", ServiceRate: 1}},
		{name: "negative class service", cfg: ProcessorConfig{
			Name:         "x",
			ClassService: map[TaskClass]ClassService{TaskActivity: {ServiceMs: -1}},
		}},
		{name: "negative class rate", cfg: ProcessorConfig{
			Name:         "x",
			ClassService: map[TaskClass]ClassService{TaskActivity: {ServiceRate: -1}},
		}},
		{name: "non-finite class rate", cfg: ProcessorConfig{
			Name:         "x",
			ClassService: map[TaskClass]ClassService{TaskActivity: {ServiceRate: math.Inf(1)}},
		}},
		{name: "class rate without source", cfg: ProcessorConfig{
			Name:         "x",
			ClassService: map[TaskClass]ClassService{TaskActivity: {ServiceRate: 1}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("expected panic")
				}
			}()
			NewProcessor(sim, tt.cfg)
		})
	}
}

func TestProcessorClassServicePanicNamesProcessor(t *testing.T) {
	sim := newSim(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic")
		}
		if msg, ok := r.(string); !ok || !strings.Contains(msg, "class-svc") {
			t.Fatalf("panic %q does not name the processor", r)
		}
	}()
	NewProcessor(sim, ProcessorConfig{
		Name:         "class-svc",
		ClassService: map[TaskClass]ClassService{TaskActivity: {ServiceRate: 1}},
	})
}
