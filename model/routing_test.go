package model

import (
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
)

// TestProcessorProbabilisticSplit drives 100,000 completions through a
// processor with edge weights 0.2 and 0.3 and exit weight 0.5. The realized
// split must land within one percentage point of each weight, and the router
// must draw exactly one uniform value per completion.
func TestProcessorProbabilisticSplit(t *testing.T) {
	sim := newSim(t)
	rng := sim.Substream("test.route.split")
	draws := 0
	src := dists.FuncSource(func() float64 {
		draws++
		return rng.Float64()
	})
	const n = 100_000
	p := NewProcessor(sim, ProcessorConfig{
		Name:       "router",
		Budget:     1,
		ServiceMs:  0,
		Route:      RouteProbabilistic,
		RouteSrc:   src,
		ExitWeight: 0.5,
	})
	b := NewTopologyBuilder(sim)
	a := NewTaskQueue(sim, TaskQueueConfig{Name: "a"})
	c := NewTaskQueue(sim, TaskQueueConfig{Name: "c"})
	b.ConnectWeighted(p, a, nil, 0.2)
	b.ConnectWeighted(p, c, nil, 0.3)

	tasks := make([]Task, n)
	for i := range tasks {
		tasks[i] = Task{ID: uint64(i + 1), Attempt: 1}
	}
	p.Enqueue(tasks)
	p.Tick(0)
	sim.Run()

	if p.Served() != n {
		t.Fatalf("Served=%d want %d", p.Served(), n)
	}
	if draws != n {
		t.Fatalf("routing draws=%d want exactly %d (one per completion)", draws, n)
	}
	if got := a.Len() + c.Len() + int(p.Exited()); got != n {
		t.Fatalf("routed %d tasks, want %d", got, n)
	}
	checkShare(t, "edge 0.2", a.Len(), n, 0.2)
	checkShare(t, "edge 0.3", c.Len(), n, 0.3)
	checkShare(t, "exit 0.5", int(p.Exited()), n, 0.5)
}

func checkShare(t *testing.T, name string, got, total int, want float64) {
	t.Helper()
	share := float64(got) / float64(total)
	t.Logf("%s: %d/%d = %.4f (want %.2f)", name, got, total, share, want)
	if math.Abs(share-want) > 0.01 {
		t.Errorf("%s realized share %.4f, want %.2f within 0.01", name, share, want)
	}
}

// TestProcessorProbabilisticOrder verifies that edges are selected in the
// order they were connected, with the exit weight last.
func TestProcessorProbabilisticOrder(t *testing.T) {
	tests := []struct {
		draw float64
		want string
	}{
		{draw: 0.19, want: "first"},
		{draw: 0.20, want: "second"},
		{draw: 0.59, want: "second"},
		{draw: 0.61, want: "exit"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			sim := newSim(t)
			p := NewProcessor(sim, ProcessorConfig{
				Name: "router", Budget: 1, ServiceMs: 0,
				Route:      RouteProbabilistic,
				RouteSrc:   dists.FuncSource(func() float64 { return tt.draw }),
				ExitWeight: 0.4,
			})
			b := NewTopologyBuilder(sim)
			first := NewTaskQueue(sim, TaskQueueConfig{Name: "first"})
			second := NewTaskQueue(sim, TaskQueueConfig{Name: "second"})
			b.ConnectWeighted(p, first, nil, 0.2)
			b.ConnectWeighted(p, second, nil, 0.4)
			p.Enqueue([]Task{{ID: 1}})
			p.Tick(0)
			sim.Run()

			switch tt.want {
			case "first":
				if first.Len() != 1 || second.Len() != 0 || p.Exited() != 0 {
					t.Fatalf("first=%d second=%d exited=%d", first.Len(), second.Len(), p.Exited())
				}
			case "second":
				if first.Len() != 0 || second.Len() != 1 || p.Exited() != 0 {
					t.Fatalf("first=%d second=%d exited=%d", first.Len(), second.Len(), p.Exited())
				}
			case "exit":
				if first.Len() != 0 || second.Len() != 0 || p.Exited() != 1 {
					t.Fatalf("first=%d second=%d exited=%d", first.Len(), second.Len(), p.Exited())
				}
			}
		})
	}
}

// TestProcessorClassRouting sends each class to its matching edge and exits
// unmatched tasks, drawing no randomness.
func TestProcessorClassRouting(t *testing.T) {
	sim := newSim(t)
	draws := 0
	p := NewProcessor(sim, ProcessorConfig{
		Name: "router", Budget: 1, ServiceMs: 0,
		Route:    RouteByClass,
		RouteSrc: dists.FuncSource(func() float64 { draws++; return 0.5 }),
	})
	b := NewTopologyBuilder(sim)
	activity := NewTaskQueue(sim, TaskQueueConfig{Name: "activity"})
	schedule := NewTaskQueue(sim, TaskQueueConfig{Name: "schedule"})
	b.ConnectClass(p, activity, nil, TaskActivity)
	b.ConnectClass(p, schedule, nil, TaskWfSchedule)
	if _, err := b.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}

	p.Enqueue([]Task{
		{ID: 1, Class: TaskActivity},
		{ID: 2, Class: TaskWfSchedule},
		{ID: 3, Class: TaskActivity},
		{ID: 4, Class: TaskWfComplete}, // no edge: exits
		{ID: 5, Class: TaskWfSchedule},
		{ID: 6, Class: TaskActivity},
	})
	p.Tick(0)
	sim.Run()

	if activity.Len() != 3 || schedule.Len() != 2 || p.Exited() != 1 {
		t.Fatalf("activity=%d schedule=%d exited=%d, want 3/2/1", activity.Len(), schedule.Len(), p.Exited())
	}
	if draws != 0 {
		t.Fatalf("class routing drew %d random values, want 0", draws)
	}
}

// TestProcessorExitRunsCompletionHook verifies that a task leaving through
// the exit weight still runs the OnComplete hooks.
func TestProcessorExitRunsCompletionHook(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{
		Name: "router", Budget: 1, ServiceMs: 0,
		Route:      RouteProbabilistic,
		RouteSrc:   dists.FuncSource(func() float64 { return 0.99 }),
		ExitWeight: 1,
	})
	var hooked int
	p.OnComplete(func(Task, core.SimTime) { hooked++ })
	p.Enqueue([]Task{{ID: 1}})
	p.Tick(0)
	sim.Run()

	if hooked != 1 || p.Exited() != 1 || p.Served() != 1 {
		t.Fatalf("hooked=%d exited=%d served=%d, want 1/1/1", hooked, p.Exited(), p.Served())
	}
}

// TestProcessorProbabilisticDeterministic runs the same seeded topology
// twice and requires identical routing outcomes.
func TestProcessorProbabilisticDeterministic(t *testing.T) {
	run := func() (int, int, uint64) {
		sim := newSim(t)
		p := NewProcessor(sim, ProcessorConfig{
			Name: "router", Budget: 1, ServiceMs: 0,
			Route:      RouteProbabilistic,
			RouteSrc:   sim.Substream("test.route.determinism"),
			ExitWeight: 0.25,
		})
		b := NewTopologyBuilder(sim)
		a := NewTaskQueue(sim, TaskQueueConfig{Name: "a"})
		c := NewTaskQueue(sim, TaskQueueConfig{Name: "c"})
		b.ConnectWeighted(p, a, nil, 0.25)
		b.ConnectWeighted(p, c, nil, 0.5)
		tasks := make([]Task, 10_000)
		for i := range tasks {
			tasks[i] = Task{ID: uint64(i + 1)}
		}
		p.Enqueue(tasks)
		p.Tick(0)
		sim.Run()
		return a.Len(), c.Len(), p.Exited()
	}
	a1, c1, e1 := run()
	a2, c2, e2 := run()
	if a1 != a2 || c1 != c2 || e1 != e2 {
		t.Fatalf("run 1 = (%d,%d,%d), run 2 = (%d,%d,%d)", a1, c1, e1, a2, c2, e2)
	}
}

// TestProcessorRouteBuildErrors checks every invalid routing configuration
// is a Build error naming the processor.
func TestProcessorRouteBuildErrors(t *testing.T) {
	zeroSrc := func() dists.Source { return dists.FuncSource(func() float64 { return 0.5 }) }
	tests := []struct {
		name string
		cfg  ProcessorConfig
		wire func(*TopologyBuilder)
	}{
		{
			name: "weighted edge on broadcast processor",
			cfg:  ProcessorConfig{Name: "router"},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, 1)
			},
		},
		{
			name: "class edge on broadcast processor",
			cfg:  ProcessorConfig{Name: "router"},
			wire: func(b *TopologyBuilder) {
				b.ConnectClass(b.Processor("router"), b.Queue("out"), nil, TaskActivity)
			},
		},
		{
			name: "broadcast edge on probabilistic processor",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: 1,
			},
			wire: func(b *TopologyBuilder) {
				b.Connect(b.Processor("router"), b.Queue("out"), nil)
			},
		},
		{
			name: "probabilistic without source",
			cfg:  ProcessorConfig{Name: "router", Route: RouteProbabilistic, ExitWeight: 1},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, 1)
			},
		},
		{
			name: "negative edge weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: 1,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, -1)
			},
		},
		{
			name: "NaN edge weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: 1,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, math.NaN())
			},
		},
		{
			name: "infinite edge weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: 1,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, math.Inf(1))
			},
		},
		{
			name: "negative exit weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: -1,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, 1)
			},
		},
		{
			name: "zero total weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: 0,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, 0)
			},
		},
		{
			name: "overflowing total weight",
			cfg: ProcessorConfig{
				Name: "router", Route: RouteProbabilistic, RouteSrc: zeroSrc(), ExitWeight: math.MaxFloat64,
			},
			wire: func(b *TopologyBuilder) {
				b.ConnectWeighted(b.Processor("router"), b.Queue("out"), nil, math.MaxFloat64)
			},
		},
		{
			name: "broadcast edge on class processor",
			cfg:  ProcessorConfig{Name: "router", Route: RouteByClass},
			wire: func(b *TopologyBuilder) {
				b.Connect(b.Processor("router"), b.Queue("out"), nil)
			},
		},
		{
			name: "duplicate class edge",
			cfg:  ProcessorConfig{Name: "router", Route: RouteByClass},
			wire: func(b *TopologyBuilder) {
				b.ConnectClass(b.Processor("router"), b.Queue("out"), nil, TaskActivity)
				b.ConnectClass(b.Processor("router"), b.Queue("out2"), nil, TaskActivity)
			},
		},
		{
			name: "unknown route mode",
			cfg:  ProcessorConfig{Name: "router", Route: RouteMode(99)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sim := newSim(t)
			b := NewTopologyBuilder(sim)
			b.AddQueue("out", 0)
			b.AddQueue("out2", 0)
			b.AddProcessor(tt.cfg)
			if tt.wire != nil {
				tt.wire(b)
			}
			_, err := b.Build()
			if err == nil {
				t.Fatal("Build succeeded, want routing error")
			}
			if !strings.Contains(err.Error(), "router") {
				t.Fatalf("error %q does not name the processor", err)
			}
		})
	}
}

// TestProcessorBroadcastDefault verifies the zero-value route keeps the
// original fan-out behavior.
func TestProcessorBroadcastDefault(t *testing.T) {
	sim := newSim(t)
	p := NewProcessor(sim, ProcessorConfig{Name: "router", Budget: 1, ServiceMs: 0})
	b := NewTopologyBuilder(sim)
	a := NewTaskQueue(sim, TaskQueueConfig{Name: "a"})
	c := NewTaskQueue(sim, TaskQueueConfig{Name: "c"})
	b.Connect(p, a, nil)
	b.Connect(p, c, nil)
	p.Enqueue([]Task{{ID: 1}})
	p.Tick(0)
	sim.Run()

	if a.Len() != 1 || c.Len() != 1 || p.Exited() != 0 {
		t.Fatalf("a=%d c=%d exited=%d, want 1/1/0", a.Len(), c.Len(), p.Exited())
	}
}
