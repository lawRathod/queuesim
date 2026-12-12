package simulate

import (
	"fmt"
	"math"
	"strconv"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
	"github.com/lawRathod/queuesim/spec"
)

const probEpsilon = 1e-12

// routePlan is how one station's processor forwards completions. The model
// routes per processor, not per class, so either every served class has the
// same row (probabilistic weights) or every class has one deterministic
// destination or exit (class routing).
type routePlan struct {
	mode       model.RouteMode
	dests      []int
	weights    []float64
	exitWeight float64
	classDest  []int // RouteByClass: destination station, or -1 for exit
}

// planRoute returns the station's forwarding plan or why the model cannot
// express the classes' routing rows.
func planRoute(r *spec.Resolved, s int) (routePlan, string) {
	var served []int
	for c := range r.Classes {
		if r.Classes[c].Visits[s] > 0 {
			served = append(served, c)
		}
	}
	if len(served) == 0 {
		return routePlan{mode: model.RouteBroadcast}, ""
	}
	first := served[0]
	dests, weights, exit := routingRow(r, first, s)
	identical := true
	for _, c := range served[1:] {
		d2, w2, e2 := routingRow(r, c, s)
		if !sameRow(dests, weights, exit, d2, w2, e2) {
			identical = false
			break
		}
	}
	if identical {
		return routePlan{mode: model.RouteProbabilistic, dests: dests, weights: weights, exitWeight: exit}, ""
	}

	classDest := make([]int, len(r.Classes))
	for i := range classDest {
		classDest[i] = -1
	}
	for _, c := range served {
		d2, _, e2 := routingRow(r, c, s)
		if len(d2)+boolInt(e2 > 0) > 1 {
			return routePlan{}, fmt.Sprintf("classes at this station have different routing rows, and class %q has more than one possible destination or an exit; the simulator routes per processor, not per class", r.Classes[c].Name)
		}
		if len(d2) == 1 {
			classDest[c] = d2[0]
		}
	}
	return routePlan{mode: model.RouteByClass, classDest: classDest}, ""
}

// routingRow returns the positive destination probabilities in station order
// and the exit probability for class c leaving station s.
func routingRow(r *spec.Resolved, c, s int) (dests []int, weights []float64, exit float64) {
	for t, p := range r.Classes[c].P[s] {
		if p > 0 {
			dests = append(dests, t)
			weights = append(weights, p)
		}
	}
	return dests, weights, r.Classes[c].Exit[s]
}

func sameRow(d1 []int, w1 []float64, e1 float64, d2 []int, w2 []float64, e2 float64) bool {
	if len(d1) != len(d2) || !sameProb(e1, e2) {
		return false
	}
	for i := range d1 {
		if d1[i] != d2[i] || !sameProb(w1[i], w2[i]) {
			return false
		}
	}
	return true
}

func sameProb(a, b float64) bool { return math.Abs(a-b) <= probEpsilon }

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// delayBudget bounds a delay station's in-flight tasks: enough for every
// closed population that visits it, plus openDelayBudget when an open class
// does.
func delayBudget(r *spec.Resolved, s int) int {
	budget := 0
	open := false
	for c := range r.Classes {
		if r.Classes[c].Visits[s] <= 0 {
			continue
		}
		if r.Classes[c].Open {
			open = true
			continue
		}
		budget += r.Classes[c].Population
	}
	if open {
		budget += openDelayBudget
	}
	if budget < 1 {
		budget = 1
	}
	return budget
}

// namePool makes node names unique even if a station's name collides with an
// internal name.
type namePool struct{ used map[string]bool }

func newNamePool() *namePool { return &namePool{used: make(map[string]bool)} }

func (p *namePool) take(base string) string {
	name := base
	for i := 1; p.used[name]; i++ {
		name = base + "#" + strconv.Itoa(i)
	}
	p.used[name] = true
	return name
}

// stationState tracks one station's per-class occupancy, visits, completions
// and blocking during one replication.
type stationState struct {
	servers     int
	warmupMs    int64
	horizonMs   int64
	proc        *model.Processor
	arrivalAt   map[uint64]int64
	outstanding []int
	attempts    []uint64
	blocked     []uint64
	served      []uint64
	respSum     []float64
	respN       []uint64
	qlen        []*experiment.WarmupMean
	util        *experiment.WarmupMean
}

func newStationState(st *spec.RStation, classes int, cfg runOptions, proc *model.Processor) *stationState {
	s := &stationState{
		servers:     st.Servers,
		warmupMs:    cfg.warmupMs,
		horizonMs:   cfg.horizonMs,
		proc:        proc,
		arrivalAt:   make(map[uint64]int64),
		outstanding: make([]int, classes),
		attempts:    make([]uint64, classes),
		blocked:     make([]uint64, classes),
		served:      make([]uint64, classes),
		respSum:     make([]float64, classes),
		respN:       make([]uint64, classes),
		qlen:        make([]*experiment.WarmupMean, classes),
	}
	for c := range s.qlen {
		s.qlen[c] = &experiment.WarmupMean{WarmupMs: cfg.warmupMs}
	}
	if st.Servers > 0 {
		s.util = &experiment.WarmupMean{WarmupMs: cfg.warmupMs}
	}
	return s
}

// arrive records an offered task. Admitted tasks enter the outstanding count
// used for queue_len; blocked tasks only count toward the blocking fraction.
func (s *stationState) arrive(task model.Task, at core.SimTime, admitted bool) {
	atMs := at.Int64()
	if atMs > s.horizonMs {
		return
	}
	c := int(task.Class)
	if c < 0 || c >= len(s.outstanding) {
		return
	}
	if atMs >= s.warmupMs {
		s.attempts[c]++
		if !admitted {
			s.blocked[c]++
			return
		}
	} else if !admitted {
		return
	}
	s.outstanding[c]++
	s.arrivalAt[task.ID] = atMs
}

// complete records a service completion, its station sojourn and its
// contribution to throughput.
func (s *stationState) complete(task model.Task, at core.SimTime) {
	atMs := at.Int64()
	c := int(task.Class)
	if c < 0 || c >= len(s.outstanding) {
		return
	}
	if s.outstanding[c] > 0 {
		s.outstanding[c]--
	}
	arrived, ok := s.arrivalAt[task.ID]
	if ok {
		delete(s.arrivalAt, task.ID)
		if atMs >= s.warmupMs && atMs <= s.horizonMs && arrived >= s.warmupMs {
			s.respSum[c] += float64(atMs - arrived)
			s.respN[c]++
		}
	}
	if atMs >= s.warmupMs && atMs <= s.horizonMs {
		s.served[c]++
	}
}

// networkState records open-class exits for end-to-end response time and
// network throughput.
type networkState struct {
	classes   []spec.RClass
	warmupMs  int64
	horizonMs int64
	exitN     []uint64
	netSum    []float64
	netN      []uint64
}

func newNetworkState(r *spec.Resolved, cfg runOptions) *networkState {
	return &networkState{
		classes:   r.Classes,
		warmupMs:  cfg.warmupMs,
		horizonMs: cfg.horizonMs,
		exitN:     make([]uint64, len(r.Classes)),
		netSum:    make([]float64, len(r.Classes)),
		netN:      make([]uint64, len(r.Classes)),
	}
}

func (n *networkState) exit(task model.Task, at core.SimTime) {
	c := int(task.Class)
	if c < 0 || c >= len(n.exitN) || !n.classes[c].Open {
		return
	}
	atMs := at.Int64()
	if atMs < n.warmupMs || atMs > n.horizonMs {
		return
	}
	n.exitN[c]++
	if task.BornMs >= n.warmupMs {
		n.netSum[c] += float64(atMs - task.BornMs)
		n.netN[c]++
	}
}

// runReplication builds and runs one replication, returning every metric in
// the spec's time unit keyed by measure order.
func runReplication(r *spec.Resolved, cfg runOptions, descs []measureDesc, seed int64) (map[string]float64, error) {
	sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
	if err != nil {
		return nil, err
	}
	b := model.NewTopologyBuilder(sim)
	nS, nC := len(r.Stations), len(r.Classes)
	names := newNamePool()
	queues := make([]*model.TaskQueue, nS)
	procs := make([]*model.Processor, nS)
	plans := make([]routePlan, nS)

	for s := range r.Stations {
		st := &r.Stations[s]
		plan, reason := planRoute(r, s)
		if reason != "" {
			return nil, fmt.Errorf("station %q: %s", st.Name, reason)
		}
		plans[s] = plan
		qName := names.take("spec.simulate." + st.Name + ".queue")
		pName := names.take("spec.simulate." + st.Name + ".service")
		b.AddQueue(qName, 0)
		budget := st.Servers
		if budget == 0 {
			budget = delayBudget(r, s)
		}
		classService := make(map[model.TaskClass]model.ClassService)
		for c := range r.Classes {
			if st.Service[c] == nil || r.Classes[c].Visits[s] <= 0 {
				continue
			}
			dist, err := sampler(st.Service[c], cfg.scale,
				sim.Substream("spec.simulate.service."+st.Name+"."+r.Classes[c].Name))
			if err != nil {
				return nil, fmt.Errorf("station %q class %q: %w", st.Name, r.Classes[c].Name, err)
			}
			classService[model.TaskClass(c)] = model.ClassService{ServiceDist: dist}
		}
		pcfg := model.ProcessorConfig{
			Name:         pName,
			Budget:       budget,
			Capacity:     st.Capacity,
			ClassService: classService,
		}
		switch plan.mode {
		case model.RouteProbabilistic:
			pcfg.Route = model.RouteProbabilistic
			pcfg.RouteSrc = sim.Substream("spec.simulate.route." + st.Name)
			pcfg.ExitWeight = plan.exitWeight
		case model.RouteByClass:
			pcfg.Route = model.RouteByClass
		}
		b.AddProcessor(pcfg)
		b.Feed(b.Queue(qName), b.Processor(pName))
		queues[s] = b.Queue(qName)
		procs[s] = b.Processor(pName)
	}

	for s := range r.Stations {
		switch plans[s].mode {
		case model.RouteProbabilistic:
			for i, dst := range plans[s].dests {
				b.ConnectWeighted(procs[s], queues[dst], nil, plans[s].weights[i])
			}
		case model.RouteByClass:
			for c, dst := range plans[s].classDest {
				if dst >= 0 {
					b.ConnectClass(procs[s], queues[dst], nil, model.TaskClass(c))
				}
			}
		}
	}

	var sources []*model.ArrivalSource
	for c := range r.Classes {
		class := &r.Classes[c]
		if !class.Open {
			continue
		}
		var targets []int
		for t, p := range class.Source {
			if p > 0 {
				targets = append(targets, t)
			}
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("class %q: source has no destination", class.Name)
		}
		queue := queues[targets[0]]
		if len(targets) > 1 {
			iq := names.take("spec.simulate.source." + class.Name + ".queue")
			rp := names.take("spec.simulate.source." + class.Name + ".router")
			b.AddQueue(iq, 0)
			b.AddProcessor(model.ProcessorConfig{
				Name:      rp,
				Budget:    0,
				ServiceMs: 0,
				Route:     model.RouteProbabilistic,
				RouteSrc:  sim.Substream("spec.simulate.source." + class.Name + ".route"),
			})
			b.Feed(b.Queue(iq), b.Processor(rp))
			for _, t := range targets {
				b.ConnectWeighted(b.Processor(rp), queues[t], nil, class.Source[t])
			}
			queue = b.Queue(iq)
		}
		acfg := model.ArrivalConfig{
			Queue:   queue,
			EndMs:   cfg.horizonMs,
			Name:    "spec.simulate.arrival." + class.Name,
			FirstID: taskIDBase(c) + 1,
			Class:   model.TaskClass(c),
		}
		if class.Arrival.Kind == spec.Exp {
			sources = append(sources, model.NewPoissonSource(sim, acfg, 1/(class.Arrival.Mean*cfg.scale)))
			continue
		}
		dist, err := sampler(&class.Arrival, cfg.scale,
			sim.Substream("spec.simulate.arrival."+class.Name))
		if err != nil {
			return nil, fmt.Errorf("class %q arrival: %w", class.Name, err)
		}
		sources = append(sources, model.NewRenewalSource(sim, acfg, positiveGap{dist: dist}))
	}

	states := make([]*stationState, nS)
	for s := range r.Stations {
		states[s] = newStationState(&r.Stations[s], nC, cfg, procs[s])
	}
	net := newNetworkState(r, cfg)
	for s := range states {
		state := states[s]
		procs[s].OnArrive(state.arrive)
		procs[s].OnComplete(state.complete)
		procs[s].OnExit(net.exit)
	}
	b.AddHook(func(now core.SimTime) {
		at := now.Int64()
		if at > cfg.horizonMs {
			return
		}
		for _, state := range states {
			if state.util != nil {
				state.util.Observe(at, float64(state.proc.InFlight())/float64(state.servers))
			}
			for c := range state.qlen {
				state.qlen[c].Observe(at, float64(state.outstanding[c]))
			}
		}
	})
	b.SetEnd(cfg.horizonMs)

	topo, err := b.Build()
	if err != nil {
		return nil, err
	}

	// All closed customers start at their Ref station at time 0. Seeding
	// after Build arms the queues' exact-time delivery, so service starts in
	// the same millisecond.
	for c := range r.Classes {
		class := &r.Classes[c]
		if class.Open {
			continue
		}
		if class.Ref < 0 {
			return nil, fmt.Errorf("class %q: closed class has no ref station", class.Name)
		}
		for i := 0; i < class.Population; i++ {
			queues[class.Ref].Add(model.Task{
				ID:      taskIDBase(c) + uint64(i) + 1,
				Attempt: 1,
				Class:   model.TaskClass(c),
			})
		}
	}
	for _, src := range sources {
		src.Start()
	}
	topo.Run()

	return replicationMetrics(r, cfg, descs, states, net)
}

// positiveGap keeps a renewal inter-arrival sample strictly positive. A
// uniform arrival distribution may include zero as its minimum.
type positiveGap struct{ dist model.ServiceDist }

func (p positiveGap) Sample() float64 {
	if v := p.dist.Sample(); v > 0 {
		return v
	}
	return 1e-12
}

// taskIDBase keeps task IDs disjoint across classes: 2^40 IDs per class.
func taskIDBase(c int) uint64 { return (uint64(c) + 1) << 40 }

func replicationMetrics(r *spec.Resolved, cfg runOptions, descs []measureDesc, states []*stationState, net *networkState) (map[string]float64, error) {
	windowMs := float64(cfg.horizonMs - cfg.warmupMs)
	metrics := make(map[string]float64, len(descs))
	for i, d := range descs {
		v, err := measureValue(r, cfg, d, states, net, windowMs)
		if err != nil {
			return nil, fmt.Errorf("%s %s/%s: %w", d.name, d.station, d.class, err)
		}
		metrics[metricKey(i)] = toSpecUnit(d.name, v, cfg.scale)
	}
	return metrics, nil
}

func measureValue(r *spec.Resolved, cfg runOptions, d measureDesc, states []*stationState, net *networkState, windowMs float64) (float64, error) {
	switch d.name {
	case spec.Utilization:
		return states[d.stationIdx].util.Mean(), nil
	case spec.Blocking:
		st := states[d.stationIdx]
		var attempts, blocked uint64
		for c := range st.attempts {
			attempts += st.attempts[c]
			blocked += st.blocked[c]
		}
		if attempts == 0 {
			return 0, nil
		}
		return float64(blocked) / float64(attempts), nil
	case spec.QueueLen:
		return states[d.stationIdx].qlen[d.classIdx].Mean(), nil
	case spec.Throughput:
		if d.stationIdx >= 0 {
			return float64(states[d.stationIdx].served[d.classIdx]) / windowMs, nil
		}
		class := &r.Classes[d.classIdx]
		if class.Open {
			return float64(net.exitN[d.classIdx]) / windowMs, nil
		}
		return closedThroughput(r, d.classIdx, states, windowMs)
	case spec.ResponseTime:
		if d.stationIdx >= 0 {
			st := states[d.stationIdx]
			if st.respN[d.classIdx] == 0 {
				return 0, fmt.Errorf("no completed visits after warm-up; increase Horizon")
			}
			return st.respSum[d.classIdx] / float64(st.respN[d.classIdx]), nil
		}
		class := &r.Classes[d.classIdx]
		if class.Open {
			if net.netN[d.classIdx] == 0 {
				return 0, fmt.Errorf("no completed arrivals after warm-up; increase Horizon")
			}
			return net.netSum[d.classIdx] / float64(net.netN[d.classIdx]), nil
		}
		x, err := closedThroughput(r, d.classIdx, states, windowMs)
		if err != nil {
			return 0, err
		}
		return float64(class.Population)/x - delayDemandMs(r, d.classIdx, cfg.scale), nil
	default:
		return 0, fmt.Errorf("unknown measure %q", d.name)
	}
}

// closedThroughput returns a closed class's cycle rate in completions per
// simulated millisecond, measured at its Ref station.
func closedThroughput(r *spec.Resolved, c int, states []*stationState, windowMs float64) (float64, error) {
	class := &r.Classes[c]
	if class.Ref < 0 {
		return 0, fmt.Errorf("closed class has no ref station")
	}
	x := float64(states[class.Ref].served[c]) / windowMs
	if x <= 0 {
		return 0, fmt.Errorf("no completions at ref station after warm-up; increase Horizon")
	}
	return x, nil
}

// delayDemandMs is the class's think time per cycle: the sum of its demands at
// delay stations, converted to milliseconds.
func delayDemandMs(r *spec.Resolved, c int, scale float64) float64 {
	var z float64
	for s := range r.Stations {
		if r.Stations[s].Servers == 0 {
			z += r.Demand(c, s)
		}
	}
	return z * scale
}

// toSpecUnit converts an internal millisecond time or per-millisecond rate to
// the spec's unit.
func toSpecUnit(name string, v, scale float64) float64 {
	if scale == 1 {
		return v
	}
	switch name {
	case spec.Throughput:
		return v * scale
	case spec.ResponseTime:
		return v / scale
	default:
		return v
	}
}
