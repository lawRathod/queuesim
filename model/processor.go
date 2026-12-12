package model

import (
	"math"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
)

// ProcessorConfig configures a Processor (a "queue → worker → queue" box).
// A Processor consumes tasks from its input buffer, applies a service
// time, and forwards each completed task to its registered output edges
// (through a Network when one is attached).
type ProcessorConfig struct {
	// Name identifies the processor (used in substream keys and
	// diagnostics).
	Name string
	// Budget bounds concurrent in-flight tasks; 0 = unlimited.
	Budget int
	// ServiceMs is the fixed service time in sim ticks. Used when
	// ServiceRate is 0.
	ServiceMs int64
	// ServiceRate, when > 0, samples service time from an exponential
	// distribution with this rate (events per tick): -ln(1-u)/rate.
	// Overrides ServiceMs. Requires ServiceSrc.
	ServiceRate float64
	// ServiceSrc is the deterministic Source for sampled service times.
	// Required when ServiceRate > 0.
	ServiceSrc dists.Source
}

// Processor is a deterministic service-stage component: input buffer,
// bounded in-flight budget, fixed or sampled service time, and output
// edges (each optionally carrying a Network). The topology's pump feeds
// the input buffer and calls tick; a completion starts the next buffered
// task at the same instant, and an output edge to a direct queue starts
// downstream service at that instant too.
type Processor struct {
	sim      *core.Simulation
	cfg      ProcessorConfig
	input    []Task          // buffered, awaiting dispatch (delivered by the pump)
	outputs  []*ProcessorOut // output edges in registration order
	inflight int
	served   uint64
	dropped  uint64
	// exactDispatch, when true, starts the next buffered task from complete
	// at the completion instant. The topology disables it at the horizon so
	// the tail does not start services past the run window.
	exactDispatch bool
	// onComplete runs once per completed service with the task and its
	// completion time, before the task is forwarded downstream.
	onComplete []func(Task, core.SimTime)
}

// ProcessorOut is one output edge from a processor.
type ProcessorOut struct {
	dst *TaskQueue // destination queue
	net *Network   // nil = direct (zero-cost)
}

// NewProcessor creates a Processor bound to sim. Panics on nil sim, empty
// name, negative budget, negative service time, or ServiceRate > 0 with a
// nil ServiceSrc.
func NewProcessor(sim *core.Simulation, cfg ProcessorConfig) *Processor {
	if sim == nil {
		panic("model: NewProcessor requires a non-nil simulation")
	}
	if cfg.Name == "" {
		panic("model: NewProcessor requires a name")
	}
	if cfg.Budget < 0 {
		panic("model: NewProcessor requires a non-negative budget")
	}
	if cfg.ServiceMs < 0 {
		panic("model: NewProcessor requires a non-negative ServiceMs")
	}
	if cfg.ServiceRate > 0 && cfg.ServiceSrc == nil {
		panic("model: NewProcessor requires ServiceSrc when ServiceRate > 0")
	}
	return &Processor{sim: sim, cfg: cfg, exactDispatch: true}
}

// Name returns the processor name.
func (p *Processor) Name() string { return p.cfg.Name }

// InputLen returns the number of tasks currently buffered awaiting
// dispatch.
func (p *Processor) InputLen() int { return len(p.input) }

// InFlight returns the number of tasks currently being serviced.
func (p *Processor) InFlight() int { return p.inflight }

// Budget returns the configured in-flight budget (0 = unlimited).
func (p *Processor) Budget() int { return p.cfg.Budget }

// OnComplete registers a callback invoked once per completed service, with
// the task and its completion time. Callbacks run in registration order,
// before the task is forwarded to the processor's output edges. They must be
// read-only observers: they run on the simulation path, so they may not
// mutate the simulation, draw RNG, or schedule events.
func (p *Processor) OnComplete(fn func(Task, core.SimTime)) {
	if fn == nil {
		panic("model: OnComplete requires a non-nil func")
	}
	p.onComplete = append(p.onComplete, fn)
}

// Served returns the total number of completed (serviced) tasks.
func (p *Processor) Served() uint64 { return p.served }

// Dropped returns the total number of tasks dropped by the processor's
// output networks.
func (p *Processor) Dropped() uint64 { return p.dropped }

// AddOutput registers a downstream queue as an output edge. net may be nil
// for a direct zero-cost edge.
func (p *Processor) AddOutput(dst *TaskQueue, net *Network) {
	if dst == nil {
		panic("model: AddOutput requires a non-nil destination queue")
	}
	p.outputs = append(p.outputs, &ProcessorOut{dst: dst, net: net})
}

// Enqueue buffers delivered tasks into the processor's input (called by the
// topology's delivery paths: the pump and a queue's exact-time wake hook).
// Deterministic: appended in call order.
func (p *Processor) Enqueue(tasks []Task) {
	p.input = append(p.input, tasks...)
}

// Tick is called by the pump at each boundary: it dispatches up to the
// in-flight budget, scheduling each service completion. Deterministic:
// input FIFO order, no RNG draws beyond the optional service-time sample.
func (p *Processor) Tick(now core.SimTime) { p.dispatch(now) }

// dispatch starts buffered tasks up to the in-flight budget. It runs from
// Tick at pump boundaries and from complete when a service frees a slot, so
// a queued task starts at the exact simulated time a server becomes free.
func (p *Processor) dispatch(now core.SimTime) {
	for p.cfg.Budget == 0 || p.inflight < p.cfg.Budget {
		if len(p.input) == 0 {
			break
		}
		task := p.input[0]
		p.input = p.input[1:]
		p.inflight++
		svc := p.cfg.ServiceMs
		if p.cfg.ServiceRate > 0 {
			u := p.cfg.ServiceSrc.Float64()
			if u <= 0 {
				u = 1e-9
			}
			svc = int64(math.Round(-math.Log(1-u) / p.cfg.ServiceRate))
			if svc < 0 {
				svc = 0
			}
		}
		p.sim.ScheduleIn(svc, func(*core.Simulation) { p.complete(task) })
	}
}

// complete finalizes one service: decrements in-flight, notifies completion
// observers, forwards the task through every output edge (through the edge's
// network when set), then starts the next buffered task at the same
// simulated time. A direct output queue starts its downstream service at
// this instant too, through the queue's wake hook.
func (p *Processor) complete(task Task) {
	now := p.sim.Now()
	p.inflight--
	p.served++
	for _, fn := range p.onComplete {
		fn(task, now)
	}
	for _, out := range p.outputs {
		if out.net != nil {
			if !out.net.Transmit(task, now) {
				p.dropped++ // dropped by the network (lossy link)
			}
			continue
		}
		out.dst.AddAt(task, now)
	}
	if p.exactDispatch {
		p.dispatch(now)
	}
}
