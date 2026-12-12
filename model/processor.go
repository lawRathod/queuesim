package model

import (
	"fmt"
	"math"
	"sort"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
)

// RouteMode selects how a Processor routes each completed task.
type RouteMode int

const (
	// RouteBroadcast forwards every completed task to every output edge.
	// This is the default and preserves the original fan-out behavior.
	RouteBroadcast RouteMode = iota
	// RouteProbabilistic forwards each completed task to exactly one
	// output edge, chosen by weight, or out of the network when the draw
	// lands on ExitWeight.
	RouteProbabilistic
	// RouteByClass forwards a completed task to the output edge whose
	// class matches Task.Class. A task with no matching edge exits.
	RouteByClass
)

// String returns the route mode's name.
func (m RouteMode) String() string {
	switch m {
	case RouteBroadcast:
		return "RouteBroadcast"
	case RouteProbabilistic:
		return "RouteProbabilistic"
	case RouteByClass:
		return "RouteByClass"
	default:
		return fmt.Sprintf("RouteMode(%d)", int(m))
	}
}

// ServiceDist is a service-time distribution in simulated ms. The continuous
// godes/core/dists distributions satisfy it; build them on a named sim.Substream.
type ServiceDist interface{ Sample() float64 }

// ClassService is one class's service time at a processor.
type ClassService struct {
	// ServiceMs is the fixed service time in sim ticks, used when
	// ServiceRate is 0 and ServiceDist is nil.
	ServiceMs int64
	// ServiceRate, when > 0, samples service time from an exponential
	// distribution with this rate (events per tick), drawing from
	// ProcessorConfig.ServiceSrc.
	ServiceRate float64
	// ServiceDist, when non-nil, samples service time in simulated ms.
	// Takes precedence over ServiceRate and ServiceMs.
	ServiceDist ServiceDist
}

// ProcessorConfig configures a Processor (a "queue → worker → queue" box).
// A Processor consumes tasks from its input buffer, applies a service
// time, and routes each completed task according to Route.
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
	// Required when ServiceRate > 0 or a ClassService rate is > 0. Every
	// exponential service draws exactly one value, in dispatch order.
	ServiceSrc dists.Source
	// ServiceDist, when non-nil, samples service time in simulated ms.
	// Takes precedence over ServiceRate and ServiceMs. Build it on a named
	// sim.Substream so the same seed reproduces the same run.
	ServiceDist ServiceDist
	// Capacity bounds tasks at this station: waiting in the input buffer
	// plus in service. 0 = unbounded. A task delivered to a full station
	// is counted by Blocked and dropped without running hooks or
	// forwarding.
	Capacity int
	// ClassService overrides the service time for the classes it names.
	// A task whose class has an entry uses that entry; every other class
	// uses ServiceDist/ServiceRate/ServiceMs. A nil or empty map preserves
	// the processor's original single-class behavior and draw order.
	ClassService map[TaskClass]ClassService
	// Route selects the output routing mode. The zero value is
	// RouteBroadcast.
	Route RouteMode
	// RouteSrc is the deterministic Source for probabilistic routing
	// draws. Required when Route is RouteProbabilistic.
	RouteSrc dists.Source
	// ExitWeight is the probabilistic-routing weight of leaving the
	// network instead of taking an output edge. Only used by
	// RouteProbabilistic.
	ExitWeight float64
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
	blocked  uint64
	dropped  uint64
	exited   uint64
	// routeTotal is the summed probabilistic routing weight (edges plus
	// ExitWeight), computed by addOutput and revalidated by Build.
	routeTotal float64
	// exactDispatch, when true, starts the next buffered task from complete
	// at the completion instant. The topology disables it at the horizon so
	// the tail does not start services past the run window.
	exactDispatch bool
	// onArrive runs once per task offered to the processor's Enqueue, with
	// the delivery time and whether the station admitted it.
	onArrive []func(Task, core.SimTime, bool)
	// onComplete runs once per completed service with the task and its
	// completion time, before the task is routed.
	onComplete []func(Task, core.SimTime)
	// onExit runs once per task that leaves the network from this
	// processor, after routing decided it exits.
	onExit []func(Task, core.SimTime)
}

// ProcessorOut is one output edge from a processor.
type ProcessorOut struct {
	dst    *TaskQueue // destination queue
	net    *Network   // nil = direct (zero-cost)
	route  RouteMode  // edge kind: broadcast, weighted, or class
	weight float64    // probabilistic weight
	class  TaskClass  // class-routing key
}

// NewProcessor creates a Processor bound to sim. Panics on nil sim, empty
// name, negative budget, a negative or non-finite service time, or any
// exponential service rate with a nil ServiceSrc.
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
	if cfg.Capacity < 0 {
		panic("model: NewProcessor requires a non-negative capacity")
	}
	if cfg.ServiceMs < 0 {
		panic("model: NewProcessor requires a non-negative ServiceMs")
	}
	anyRate := cfg.ServiceRate > 0 && cfg.ServiceDist == nil
	for _, class := range sortedClasses(cfg.ClassService) {
		cs := cfg.ClassService[class]
		if cs.ServiceMs < 0 {
			panic(fmt.Sprintf("model: NewProcessor %s: class %d requires a non-negative ServiceMs", cfg.Name, int(class)))
		}
		if math.IsNaN(cs.ServiceRate) || math.IsInf(cs.ServiceRate, 0) || cs.ServiceRate < 0 {
			panic(fmt.Sprintf("model: NewProcessor %s: class %d requires a finite, non-negative ServiceRate", cfg.Name, int(class)))
		}
		if cs.ServiceRate > 0 && cs.ServiceDist == nil {
			anyRate = true
		}
	}
	if anyRate && cfg.ServiceSrc == nil {
		panic(fmt.Sprintf("model: NewProcessor %s requires ServiceSrc when any ServiceRate > 0", cfg.Name))
	}
	p := &Processor{sim: sim, cfg: cfg, exactDispatch: true}
	if cfg.Route == RouteProbabilistic {
		p.routeTotal = cfg.ExitWeight
	}
	return p
}

// sortedClasses returns the ClassService keys in ascending order so
// constructor validation and diagnostics are deterministic.
func sortedClasses(m map[TaskClass]ClassService) []TaskClass {
	if len(m) == 0 {
		return nil
	}
	classes := make([]TaskClass, 0, len(m))
	for class := range m {
		classes = append(classes, class)
	}
	sort.Slice(classes, func(i, j int) bool { return classes[i] < classes[j] })
	return classes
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

// OnArrive registers a callback invoked once per task offered to Enqueue,
// after the admission decision: admitted is true when the task entered the
// input buffer and false when Capacity rejected it. The callback receives the
// delivery time and has the same read-only rules as OnComplete.
func (p *Processor) OnArrive(fn func(Task, core.SimTime, bool)) {
	if fn == nil {
		panic("model: OnArrive requires a non-nil func")
	}
	p.onArrive = append(p.onArrive, fn)
}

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

// OnExit registers a callback invoked once per task that leaves the network
// from this processor: a RouteProbabilistic draw that lands on ExitWeight,
// or a RouteByClass task with no matching edge. It runs after OnComplete, at
// the completion time, so it can record end-to-end sojourn from
// Task.BornMs. The same read-only rules as OnComplete apply.
func (p *Processor) OnExit(fn func(Task, core.SimTime)) {
	if fn == nil {
		panic("model: OnExit requires a non-nil func")
	}
	p.onExit = append(p.onExit, fn)
}

// Served returns the total number of completed (serviced) tasks.
func (p *Processor) Served() uint64 { return p.served }

// Blocked returns the total number of tasks rejected because the station was
// full (Capacity > 0 and input plus in-flight had reached it).
func (p *Processor) Blocked() uint64 { return p.blocked }

// Dropped returns the total number of tasks dropped by the processor's
// output networks.
func (p *Processor) Dropped() uint64 { return p.dropped }

// Exited returns the total number of completed tasks that left the network
// from this processor (probabilistic exit weight or an unmatched class).
func (p *Processor) Exited() uint64 { return p.exited }

// AddOutput registers a downstream queue as a broadcast output edge. net may
// be nil for a direct zero-cost edge. A processor configured for
// probabilistic or class routing rejects broadcast edges at Build time.
func (p *Processor) AddOutput(dst *TaskQueue, net *Network) {
	p.addOutput(dst, net, RouteBroadcast, 0, 0)
}

// addOutput registers one output edge with its routing metadata.
func (p *Processor) addOutput(dst *TaskQueue, net *Network, route RouteMode, weight float64, class TaskClass) {
	if dst == nil {
		panic("model: AddOutput requires a non-nil destination queue")
	}
	p.outputs = append(p.outputs, &ProcessorOut{
		dst: dst, net: net, route: route, weight: weight, class: class,
	})
	if route == RouteProbabilistic {
		p.routeTotal += weight
	}
}

// Enqueue buffers delivered tasks into the processor's input (called by the
// topology's delivery paths: the pump and a queue's exact-time wake hook).
// Deterministic: appended in call order. With Capacity > 0 each task is
// admitted only while input plus in-flight is below the capacity; the rest
// are counted by Blocked and dropped without running completion hooks or
// forwarding. OnArrive observers see every offered task and the decision.
func (p *Processor) Enqueue(tasks []Task) {
	var now core.SimTime
	if len(p.onArrive) > 0 {
		now = p.sim.Now()
	}
	for _, task := range tasks {
		admitted := p.cfg.Capacity == 0 || len(p.input)+p.inflight < p.cfg.Capacity
		if admitted {
			p.input = append(p.input, task)
		} else {
			p.blocked++
		}
		for _, fn := range p.onArrive {
			fn(task, now, admitted)
		}
	}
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
		entry := ClassService{
			ServiceMs:   p.cfg.ServiceMs,
			ServiceRate: p.cfg.ServiceRate,
			ServiceDist: p.cfg.ServiceDist,
		}
		if cs, ok := p.cfg.ClassService[task.Class]; ok {
			entry = cs
		}
		svc := entry.ServiceMs
		switch {
		case entry.ServiceDist != nil:
			sample := entry.ServiceDist.Sample()
			if math.IsNaN(sample) || math.IsInf(sample, 0) || sample < 0 {
				panic(fmt.Sprintf("model: processor %s: service distribution returned invalid sample %v", p.cfg.Name, sample))
			}
			svc = int64(math.Round(sample))
		case entry.ServiceRate > 0:
			u := p.cfg.ServiceSrc.Float64()
			if u <= 0 {
				u = 1e-9
			}
			svc = int64(math.Round(-math.Log(1-u) / entry.ServiceRate))
			if svc < 0 {
				svc = 0
			}
		}
		p.sim.ScheduleIn(svc, func(*core.Simulation) { p.complete(task) })
	}
}

// validateRoute checks the processor's routing configuration and edges,
// caches the probabilistic total weight, and returns a Build error naming
// the processor when the configuration is inconsistent.
func (p *Processor) validateRoute() error {
	name := p.cfg.Name
	switch p.cfg.Route {
	case RouteBroadcast:
		for _, out := range p.outputs {
			if out.route != RouteBroadcast {
				return fmt.Errorf("model: processor %s: %s edge cannot be used with RouteBroadcast", name, out.route)
			}
		}
		return nil
	case RouteProbabilistic:
		if p.cfg.RouteSrc == nil {
			return fmt.Errorf("model: processor %s: RouteProbabilistic requires RouteSrc", name)
		}
		total := p.cfg.ExitWeight
		if err := checkRouteWeight(name, "exit", total); err != nil {
			return err
		}
		for _, out := range p.outputs {
			if out.route != RouteProbabilistic {
				return fmt.Errorf("model: processor %s: %s edge cannot be used with RouteProbabilistic", name, out.route)
			}
			if err := checkRouteWeight(name, "edge", out.weight); err != nil {
				return err
			}
			total += out.weight
		}
		if math.IsInf(total, 0) {
			return fmt.Errorf("model: processor %s: routing weights sum to a non-finite total", name)
		}
		if total <= 0 {
			return fmt.Errorf("model: processor %s: routing weights must sum to a positive total", name)
		}
		p.routeTotal = total
		return nil
	case RouteByClass:
		seen := make(map[TaskClass]bool, len(p.outputs))
		for _, out := range p.outputs {
			if out.route != RouteByClass {
				return fmt.Errorf("model: processor %s: %s edge cannot be used with RouteByClass", name, out.route)
			}
			if seen[out.class] {
				return fmt.Errorf("model: processor %s: duplicate class %d output edge", name, int(out.class))
			}
			seen[out.class] = true
		}
		return nil
	default:
		return fmt.Errorf("model: processor %s: unknown route mode %s", name, p.cfg.Route)
	}
}

func checkRouteWeight(proc, kind string, w float64) error {
	if math.IsNaN(w) || math.IsInf(w, 0) {
		return fmt.Errorf("model: processor %s: %s weight %v must be finite", proc, kind, w)
	}
	if w < 0 {
		return fmt.Errorf("model: processor %s: %s weight %v must be non-negative", proc, kind, w)
	}
	return nil
}

// forward transmits one task through a single output edge.
func (p *Processor) forward(out *ProcessorOut, task Task, now core.SimTime) {
	if out.net != nil {
		if !out.net.Transmit(task, now) {
			p.dropped++ // dropped by the network (lossy link)
		}
		return
	}
	out.dst.AddAt(task, now)
}

// routeProbabilistic draws exactly one uniform value per completion and
// selects one weighted edge in registration order, with the exit weight
// last. A task that lands on the exit weight leaves the network and runs no
// further output edge.
func (p *Processor) routeProbabilistic(task Task, now core.SimTime) {
	r := p.cfg.RouteSrc.Float64() * p.routeTotal
	for _, out := range p.outputs {
		if r < out.weight {
			p.forward(out, task, now)
			return
		}
		r -= out.weight
	}
	p.exit(task, now)
}

// exit counts a task leaving the network and notifies exit observers.
func (p *Processor) exit(task Task, now core.SimTime) {
	p.exited++
	for _, fn := range p.onExit {
		fn(task, now)
	}
}

// routeByClass selects the output edge whose class matches the task's class.
// It draws no randomness; an unmatched task exits.
func (p *Processor) routeByClass(task Task, now core.SimTime) {
	for _, out := range p.outputs {
		if out.class == task.Class {
			p.forward(out, task, now)
			return
		}
	}
	p.exit(task, now)
}

// complete finalizes one service: decrements in-flight, notifies completion
// observers, routes the task according to the processor's mode, then starts
// the next buffered task at the same simulated time. A direct output queue
// starts its downstream service at this instant too, through the queue's
// wake hook.
func (p *Processor) complete(task Task) {
	now := p.sim.Now()
	p.inflight--
	p.served++
	for _, fn := range p.onComplete {
		fn(task, now)
	}
	switch p.cfg.Route {
	case RouteProbabilistic:
		p.routeProbabilistic(task, now)
	case RouteByClass:
		p.routeByClass(task, now)
	default:
		for _, out := range p.outputs {
			p.forward(out, task, now)
		}
	}
	if p.exactDispatch {
		p.dispatch(now)
	}
}
