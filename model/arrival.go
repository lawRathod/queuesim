package model

import (
	"math"
	"sort"

	"github.com/lawRathod/queuesim/godes/core"
)

// Renewal is a distribution of inter-arrival times in simulated
// milliseconds. The continuous distributions in godes/core/dists (uniform,
// exponential, normal, lognormal, gamma, Erlang, Weibull, Pareto,
// triangular, empirical, deterministic) each expose Sample() float64 and
// therefore satisfy Renewal; IntegerDistribution returns int64 and does not.
// Construct the distribution with a Source tied to this simulation (normally
// sim.Substream(name)) so its draws are deterministic and isolated from
// other draw sites. dists.NewExponential takes its own seed instead of a
// Source and is not tied to the simulation seed; for exponential gaps use
// NewPoissonSource.
//
//	dist := dists.NewWeibull(2, 50, sim.Substream("model.arrival.weibull"))
//	src := model.NewRenewalSource(sim, cfg, dist)
//
// Samples must be finite and strictly positive; the arrival source panics
// otherwise rather than silently scheduling an unbounded number of tasks at
// one instant.
type Renewal interface {
	Sample() float64
}

// ArrivalConfig configures an ArrivalSource.
type ArrivalConfig struct {
	// Queue receives every injected task. It must belong to the same
	// simulation as the source.
	Queue *TaskQueue
	// EndMs is the inclusive arrival horizon. No task is scheduled after
	// this simulated millisecond. A task arriving exactly at EndMs is
	// injected.
	EndMs int64
	// Name names the source. NewPoissonSource uses it as the substream
	// name: sim.Substream("model.arrival." + Name). A renewal distribution
	// carries its own Source, so construction should give that Source a
	// named substream (see Renewal). NewReplaySource ignores Name because
	// it consumes no randomness. Two stochastic sources in one simulation
	// should use different names.
	Name string
	// FirstID is the ID assigned to the first accepted task; subsequent
	// tasks get consecutive IDs. 0 defaults to 1. Set a distinct FirstID
	// when several sources feed the same queue so their task IDs do not
	// collide.
	FirstID uint64
	// Class is stamped on every injected task. The zero value keeps
	// today's behavior (the default class).
	Class TaskClass
}

type arrivalMode uint8

const (
	arrivalPoisson arrivalMode = iota
	arrivalRenewal
	arrivalReplay
)

// ArrivalSource injects Tasks into a TaskQueue at deterministic simulated
// times until a horizon. It sets each task's ID (consecutive from
// FirstID), Attempt to 1, Class to cfg.Class, and BornMs to the task's
// scheduled arrival time.
//
// The source is not a builder node: construct it, then call Start once
// before running the simulation. Poisson and renewal arrivals schedule
// themselves one at a time, so memory is O(1) in the arrival count; replay
// arrivals are all scheduled by Start.
//
// Determinism: Poisson draws use the named substream and no other
// randomness; renewal draws use the Source the caller attached to the
// distribution; replay times are fixed. There are no goroutines and no map
// iteration, and each next-gap draw happens in arrival order.
//
// Time rounding: simulated time is whole milliseconds, but renewal and
// exponential gaps are real-valued. The source keeps a floating-point
// fractional carry across gaps and converts the accumulated gap to an
// integer number of milliseconds by truncation. Concretely, for a sampled
// gap g it adds g to carry, schedules the next arrival at
// lastMs+floor(carry), then keeps carry-floor(carry). Rounding therefore
// never accumulates: no fraction is discarded at each gap, and the
// long-run realized rate is the sampled distribution's rate (within a
// bounded sub-millisecond phase), including when the mean gap is below one
// millisecond. Two arrivals can share a millisecond when the carry does not
// cross the next integer; they are injected in draw order.
type ArrivalSource struct {
	sim   *core.Simulation
	queue *TaskQueue
	endMs int64
	name  string
	class TaskClass

	mode      arrivalMode
	ratePerMs float64 // Poisson
	renewal   Renewal
	replay    []int64 // sorted, all within [0, EndMs]

	rng   core.RNG
	carry float64
	next  uint64 // next task ID
	count uint64 // accepted arrivals

	started bool
}

func newArrivalSource(sim *core.Simulation, cfg ArrivalConfig) *ArrivalSource {
	if sim == nil {
		panic("model: ArrivalSource requires a non-nil simulation")
	}
	if cfg.Queue == nil {
		panic("model: ArrivalSource requires a non-nil queue")
	}
	if cfg.Queue.sim != sim {
		panic("model: ArrivalSource queue belongs to a different simulation")
	}
	if cfg.EndMs < 0 {
		panic("model: ArrivalSource requires a non-negative EndMs")
	}
	if cfg.FirstID == 0 {
		cfg.FirstID = 1
	}
	return &ArrivalSource{
		sim:   sim,
		queue: cfg.Queue,
		endMs: cfg.EndMs,
		name:  cfg.Name,
		class: cfg.Class,
		next:  cfg.FirstID,
	}
}

// NewPoissonSource returns a source whose inter-arrival times are
// exponential with the given rate per simulated millisecond:
//
//	P(gap > x) = exp(-ratePerMs * x), mean gap = 1/ratePerMs.
//
// The rate must be finite and positive, and cfg.Name must be non-empty.
// Each gap consumes exactly one draw from the named substream.
func NewPoissonSource(sim *core.Simulation, cfg ArrivalConfig, ratePerMs float64) *ArrivalSource {
	if !(ratePerMs > 0) || math.IsInf(ratePerMs, 0) || math.IsNaN(ratePerMs) {
		panic("model: Poisson arrival rate must be finite and > 0")
	}
	if cfg.Name == "" {
		panic("model: Poisson arrival source requires a non-empty Name")
	}
	a := newArrivalSource(sim, cfg)
	a.mode = arrivalPoisson
	a.ratePerMs = ratePerMs
	a.rng = sim.Substream("model.arrival." + cfg.Name)
	return a
}

// NewRenewalSource returns a source whose inter-arrival times are sampled
// from renewal (any continuous godes/core/dists distribution, or a user type
// with the same Sample method). Samples are interpreted as simulated
// milliseconds. The distribution should draw from a named sim.Substream;
// cfg.Name names the source but is not used to construct the distribution's
// source, because the distribution owns its Source.
//
// renewal must be non-nil and cfg.Name must be non-empty.
func NewRenewalSource(sim *core.Simulation, cfg ArrivalConfig, renewal Renewal) *ArrivalSource {
	if renewal == nil {
		panic("model: renewal arrival source requires a non-nil distribution")
	}
	if cfg.Name == "" {
		panic("model: renewal arrival source requires a non-empty Name")
	}
	a := newArrivalSource(sim, cfg)
	a.mode = arrivalRenewal
	a.renewal = renewal
	return a
}

// NewReplaySource returns a source that injects one task at each time in
// arrivalMs (simulated milliseconds). The slice is copied and sorted;
// duplicate times inject multiple tasks at that instant. Times beyond
// cfg.EndMs are ignored (the horizon truncates the trace); negative times
// are rejected.
func NewReplaySource(sim *core.Simulation, cfg ArrivalConfig, arrivalMs []int64) *ArrivalSource {
	a := newArrivalSource(sim, cfg)
	a.mode = arrivalReplay
	times := make([]int64, 0, len(arrivalMs))
	for _, at := range arrivalMs {
		if at < 0 {
			panic("model: replay arrival times must be non-negative")
		}
		if at > a.endMs {
			continue
		}
		times = append(times, at)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	a.replay = times
	return a
}

// Name returns the source's configured name.
func (a *ArrivalSource) Name() string { return a.name }

// Count returns the number of tasks accepted by the queue so far. Tasks
// rejected by a finite-capacity queue are not counted; they still consumed
// their place in the arrival process.
func (a *ArrivalSource) Count() uint64 { return a.count }

// Start schedules the source's arrivals. It must be called once, before the
// simulation runs; calling it twice panics. Arrival times are absolute
// simulated milliseconds measured from 0, so start it at time 0 (before
// sim.Run) to align the first arrival with its sampled gap.
func (a *ArrivalSource) Start() {
	if a.started {
		panic("model: ArrivalSource.Start called more than once")
	}
	a.started = true
	switch a.mode {
	case arrivalReplay:
		for _, at := range a.replay {
			at := at
			a.sim.ScheduleAt(core.SimTime(at), func(*core.Simulation) { a.inject(at) })
		}
	case arrivalPoisson, arrivalRenewal:
		a.scheduleNext(0)
	}
}

// scheduleNext draws the next gap, advances the fractional carry, and
// schedules the next arrival relative to lastMs. Arrivals beyond the
// horizon are not scheduled, which also stops the chain.
func (a *ArrivalSource) scheduleNext(lastMs int64) {
	a.carry += a.drawGap()
	// Compare before converting to int64: a heavy-tailed gap can exceed
	// the horizon by more than any int64 arithmetic should handle.
	if a.carry > float64(a.endMs-lastMs) {
		return
	}
	delta := int64(a.carry)
	a.carry -= float64(delta)
	at := lastMs + delta
	a.sim.ScheduleAt(core.SimTime(at), func(*core.Simulation) {
		a.inject(at)
		a.scheduleNext(at)
	})
}

func (a *ArrivalSource) drawGap() float64 {
	if a.mode == arrivalPoisson {
		u := a.rng.Float64()
		if u <= 0 {
			u = 1e-9 // keep the inverse CDF finite for the measure-zero u=0 draw
		}
		return -math.Log1p(-u) / a.ratePerMs
	}
	gap := a.renewal.Sample()
	if math.IsNaN(gap) || math.IsInf(gap, 0) || gap <= 0 {
		panic("model: renewal inter-arrival sample must be finite and > 0")
	}
	return gap
}

// inject offers one task to the queue at the current instant. The ID is
// only consumed when the queue accepts the task, so accepted tasks keep
// consecutive IDs even when a bounded queue rejects arrivals.
func (a *ArrivalSource) inject(at int64) {
	task := Task{ID: a.next, Attempt: 1, Class: a.class, BornMs: at}
	if !a.queue.Add(task) {
		return
	}
	a.next++
	a.count++
}
