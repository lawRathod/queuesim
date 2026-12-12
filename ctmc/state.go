package ctmc

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/lawRathod/queuesim/spec"
)

type stationKind int

const (
	kindFCFSSingle stationKind = iota
	kindFCFSMulti
	kindFCFSOrder
	kindPS
	kindDelay
	kindPriority
)

// phaseService is a phase-type representation of one class's service at one
// station. Erlang phases are sequential; a hyperexponential's phases are
// competing exponential branches.
type phaseService struct {
	phases     int
	rates      []float64 // completion rate of each phase
	start      []float64 // probability a new task starts in each phase
	sequential bool
}

func newPhaseService(d *spec.RDist) (*phaseService, error) {
	if d == nil {
		return nil, fmt.Errorf("missing service distribution")
	}
	if d.Mean <= 0 || math.IsNaN(d.Mean) || math.IsInf(d.Mean, 0) {
		return nil, fmt.Errorf("service mean %v is not positive", d.Mean)
	}
	switch d.Kind {
	case spec.Exp:
		rate := 1 / d.Mean
		if math.IsInf(rate, 0) || math.IsNaN(rate) {
			return nil, fmt.Errorf("service rate %v is not finite", rate)
		}
		return &phaseService{
			phases:     1,
			rates:      []float64{rate},
			start:      []float64{1},
			sequential: true,
		}, nil
	case spec.Erlang:
		if d.K < 1 {
			return nil, fmt.Errorf("erlang service needs k >= 1")
		}
		// k sequential phases, each exponential at rate k/mean.
		rate := float64(d.K) / d.Mean
		if math.IsInf(rate, 0) || math.IsNaN(rate) {
			return nil, fmt.Errorf("erlang service rate %v is not finite", rate)
		}
		rates := make([]float64, d.K)
		for i := range rates {
			rates[i] = rate
		}
		start := make([]float64, d.K)
		start[0] = 1
		return &phaseService{phases: d.K, rates: rates, start: start, sequential: true}, nil
	case spec.HyperExp:
		scv := d.SCV
		if scv <= 1 || math.IsNaN(scv) || math.IsInf(scv, 0) {
			return nil, fmt.Errorf("hyperexp service needs scv > 1")
		}
		p1 := (1 + math.Sqrt((scv-1)/(scv+1))) / 2
		// Balanced-means two-phase fit: branch 1 has probability p1 and rate
		// 2p1/mean, branch 2 the remainder at 2(1-p1)/mean.
		rate1 := 2 * p1 / d.Mean
		rate2 := 2 * (1 - p1) / d.Mean
		if math.IsInf(rate1, 0) || math.IsInf(rate2, 0) || math.IsNaN(rate1) || math.IsNaN(rate2) {
			return nil, fmt.Errorf("hyperexp service rates are not finite")
		}
		return &phaseService{
			phases:     2,
			rates:      []float64{rate1, rate2},
			start:      []float64{p1, 1 - p1},
			sequential: false,
		}, nil
	default:
		return nil, fmt.Errorf("service distribution %q cannot be represented by phases", d.Kind)
	}
}

// stationModel owns one station's local state layout and transitions. Local
// states are []uint32 slices inside the global state vector.
type stationModel struct {
	kind     stationKind
	name     string
	offset   int
	width    int
	servers  int
	classes  int // number of classes in the spec, for multiclass layouts
	single   int // the one served class for an FCFS single-class station
	service  *phaseService
	mean     float64 // multiclass FCFS mean service time
	phaseOff []int   // per class: offset of its phase counts in the local state
	phaseN   []int   // per class: number of phases
	services []*phaseService
	priority []int
	prioMean []float64
	// Ordered FCFS multiclass state:
	maxTasks   int // queue capacity used to size the local state
	phaseBase  int // first phase slot in the local state
	phaseSlots int // phase slots for the in-service prefix
}

func visitingClasses(r *spec.Resolved, s int) []int {
	var out []int
	for c := range r.Classes {
		if r.Classes[c].Visits[s] > 0 {
			out = append(out, c)
		}
	}
	return out
}

func newStationModel(r *spec.Resolved, s int, forceOrder bool) (*stationModel, error) {
	st := &r.Stations[s]
	m := &stationModel{
		name:    st.Name,
		servers: st.Servers,
	}
	visiting := visitingClasses(r, s)
	if st.Servers == 0 {
		m.kind = kindDelay
		if err := m.initPhases(st, visiting); err != nil {
			return nil, fmt.Errorf("station %q: %w", st.Name, err)
		}
		return m, nil
	}

	switch st.Discipline {
	case spec.FCFS:
		if len(visiting) <= 1 {
			m.kind = kindFCFSSingle
			m.single = -1
			if len(visiting) == 1 {
				m.single = visiting[0]
				svc, err := newPhaseService(st.Service[m.single])
				if err != nil {
					return nil, fmt.Errorf("station %q: %w", st.Name, err)
				}
				m.service = svc
			} else {
				m.service = &phaseService{phases: 1, rates: []float64{1}, start: []float64{1}, sequential: true}
			}
			m.width = 1 + m.service.phases
			return m, nil
		}
		m.classes = len(r.Classes)
		if !forceOrder && equalExpMeans(r, s, visiting) {
			m.kind = kindFCFSMulti
			m.mean = st.Service[visiting[0]].Mean
			m.width = 2 * m.classes
			return m, nil
		}
		m.kind = kindFCFSOrder
		if err := m.initServices(st, visiting); err != nil {
			return nil, fmt.Errorf("station %q: %w", st.Name, err)
		}
		// setOrderWidth is called once newChain knows the station's task cap.
		return m, nil

	case spec.PS:
		if st.Servers != 1 {
			return nil, fmt.Errorf("station %q: ps needs one server", st.Name)
		}
		m.kind = kindPS
		if err := m.initPhases(st, visiting); err != nil {
			return nil, fmt.Errorf("station %q: %w", st.Name, err)
		}
		return m, nil

	case spec.Priority:
		if st.Servers != 1 {
			return nil, fmt.Errorf("station %q: priority needs one server", st.Name)
		}
		m.kind = kindPriority
		m.classes = len(r.Classes)
		m.priority = make([]int, m.classes)
		m.prioMean = make([]float64, m.classes)
		for _, c := range visiting {
			d := st.Service[c]
			if d == nil || d.Kind != spec.Exp {
				return nil, fmt.Errorf("station %q: priority needs exponential service", st.Name)
			}
			m.priority[c] = st.Priority[c]
			m.prioMean[c] = 1 / d.Mean
		}
		m.width = m.classes + 1
		return m, nil

	default:
		return nil, fmt.Errorf("station %q: discipline %q is not supported", st.Name, st.Discipline)
	}
}

// equalExpMeans reports whether every visiting class has exponential service
// with one mean, so the count representation is exact.
func equalExpMeans(r *spec.Resolved, s int, visiting []int) bool {
	mean := r.Stations[s].Service[visiting[0]].Mean
	for _, c := range visiting {
		d := r.Stations[s].Service[c]
		if d == nil || d.Kind != spec.Exp || math.Abs(d.Mean-mean) > 1e-12*math.Max(1, math.Abs(mean)) {
			return false
		}
	}
	return true
}

func (m *stationModel) initServices(st *spec.RStation, visiting []int) error {
	m.services = make([]*phaseService, len(st.Service))
	for _, c := range visiting {
		svc, err := newPhaseService(st.Service[c])
		if err != nil {
			return err
		}
		m.services[c] = svc
	}
	return nil
}

func (m *stationModel) initPhases(st *spec.RStation, visiting []int) error {
	if err := m.initServices(st, visiting); err != nil {
		return err
	}
	c := len(st.Service)
	m.phaseOff = make([]int, c)
	m.phaseN = make([]int, c)
	for i := range m.phaseOff {
		m.phaseOff[i] = -1
	}
	for _, class := range visiting {
		svc := m.services[class]
		m.phaseOff[class] = m.width
		m.phaseN[class] = svc.phases
		m.width += svc.phases
	}
	return nil
}

// setOrderWidth fixes an ordered FCFS station's local layout: the task count,
// one class slot per queued or in-service task, and one phase slot per
// in-service task.
func (m *stationModel) setOrderWidth(maxTasks int) {
	m.maxTasks = maxTasks
	m.phaseBase = 1 + maxTasks
	m.phaseSlots = min(maxTasks, m.servers)
	m.width = 1 + maxTasks + m.phaseSlots
}

func (m *stationModel) local(state []uint32) []uint32 {
	return state[m.offset : m.offset+m.width]
}

func (m *stationModel) total(local []uint32) int {
	switch m.kind {
	case kindFCFSSingle:
		return int(local[0])
	case kindFCFSMulti:
		var total int
		for _, v := range local {
			total += int(v)
		}
		return total
	case kindFCFSOrder:
		return int(local[0])
	case kindPS, kindDelay:
		var total int
		for _, v := range local {
			total += int(v)
		}
		return total
	case kindPriority:
		var total int
		for c := 0; c < m.classes; c++ {
			total += int(local[c])
		}
		if local[m.classes] > 0 {
			total++
		}
		return total
	}
	return 0
}

func (m *stationModel) busy(local []uint32) int {
	switch m.kind {
	case kindFCFSSingle:
		return min(int(local[0]), m.servers)
	case kindFCFSMulti:
		var busy int
		for c := 0; c < m.classes; c++ {
			busy += int(local[c])
		}
		return busy
	case kindFCFSOrder:
		return min(int(local[0]), m.servers)
	case kindPS:
		if m.total(local) > 0 {
			return 1
		}
	case kindPriority:
		if local[m.classes] > 0 {
			return 1
		}
	}
	return 0
}

func (m *stationModel) count(local []uint32, c int) int {
	switch m.kind {
	case kindFCFSSingle:
		if c == m.single {
			return int(local[0])
		}
	case kindFCFSMulti:
		if c >= 0 && c < m.classes {
			return int(local[c] + local[m.classes+c])
		}
	case kindFCFSOrder:
		if c >= 0 && c < len(m.services) {
			n := int(local[0])
			var total int
			for i := 0; i < n; i++ {
				if int(local[1+i]) == c {
					total++
				}
			}
			return total
		}
	case kindPS, kindDelay:
		if c >= 0 && c < len(m.phaseOff) && m.phaseOff[c] >= 0 {
			off := m.phaseOff[c]
			var total int
			for _, v := range local[off : off+m.phaseN[c]] {
				total += int(v)
			}
			return total
		}
	case kindPriority:
		if c >= 0 && c < m.classes {
			n := int(local[c])
			if local[m.classes] == uint32(c+1) {
				n++
			}
			return n
		}
	}
	return 0
}

func (m *stationModel) completionRate(local []uint32, c int) float64 {
	switch m.kind {
	case kindFCFSSingle:
		if c != m.single || m.single < 0 {
			return 0
		}
		start := 0
		if m.service.sequential {
			start = m.service.phases - 1
		}
		var rate float64
		for j := start; j < m.service.phases; j++ {
			rate += float64(local[1+j]) * m.service.rates[j]
		}
		return rate
	case kindFCFSMulti:
		if c < 0 || c >= m.classes {
			return 0
		}
		return float64(local[c]) / m.mean
	case kindFCFSOrder:
		if c < 0 || c >= len(m.services) || m.services[c] == nil {
			return 0
		}
		n := int(local[0])
		inService := min(n, m.servers)
		svc := m.services[c]
		var rate float64
		for p := 0; p < inService; p++ {
			if int(local[1+p]) != c {
				continue
			}
			ph := int(local[m.phaseBase+p])
			if ph < 0 || ph >= svc.phases {
				continue
			}
			if svc.sequential {
				if ph == svc.phases-1 {
					rate += svc.rates[ph]
				}
			} else {
				rate += svc.rates[ph]
			}
		}
		return rate
	case kindPS, kindDelay:
		if c < 0 || c >= len(m.services) || m.services[c] == nil {
			return 0
		}
		svc := m.services[c]
		start := 0
		if svc.sequential {
			start = svc.phases - 1
		}
		off := m.phaseOff[c]
		var rate float64
		for j := start; j < svc.phases; j++ {
			rate += float64(local[off+j]) * svc.rates[j]
		}
		if m.kind == kindPS {
			n := m.total(local)
			if n == 0 {
				return 0
			}
			rate /= float64(n)
		}
		return rate
	case kindPriority:
		if c >= 0 && c < m.classes && local[m.classes] == uint32(c+1) {
			return m.prioMean[c]
		}
	}
	return 0
}

type localAdd struct {
	local []uint32
	prob  float64
}

// add returns the local states after adding one class-c task. A
// hyperexponential task has two possible starting phases, so the result can
// hold more than one state.
func (m *stationModel) add(local []uint32, c int) []localAdd {
	switch m.kind {
	case kindFCFSSingle:
		if c != m.single || m.single < 0 {
			return nil
		}
		if m.service.sequential {
			next := cloneLocal(local)
			next[0]++
			if int(local[0]) < m.servers {
				next[1]++
			}
			return []localAdd{{local: next, prob: 1}}
		}
		var out []localAdd
		for j, p := range m.service.start {
			if p <= 0 {
				continue
			}
			next := cloneLocal(local)
			next[0]++
			if int(local[0]) < m.servers {
				next[1+j]++
			}
			out = append(out, localAdd{local: next, prob: p})
		}
		return out

	case kindFCFSMulti:
		if c < 0 || c >= m.classes {
			return nil
		}
		next := cloneLocal(local)
		if m.total(local) < m.servers {
			next[c]++
		} else {
			next[m.classes+c]++
		}
		return []localAdd{{local: next, prob: 1}}

	case kindFCFSOrder:
		if c < 0 || c >= len(m.services) || m.services[c] == nil {
			return nil
		}
		n := int(local[0])
		if n >= m.maxTasks {
			return nil
		}
		next := cloneLocal(local)
		next[0] = uint32(n + 1)
		next[1+n] = uint32(c)
		if n >= m.servers {
			return []localAdd{{local: next, prob: 1}}
		}
		svc := m.services[c]
		var out []localAdd
		for ph, prob := range svc.start {
			if prob <= 0 {
				continue
			}
			candidate := cloneLocal(next)
			candidate[m.phaseBase+n] = uint32(ph)
			out = append(out, localAdd{local: candidate, prob: prob})
		}
		return out

	case kindPS, kindDelay:
		if c < 0 || c >= len(m.services) || m.services[c] == nil {
			return nil
		}
		svc := m.services[c]
		off := m.phaseOff[c]
		var out []localAdd
		for j, p := range svc.start {
			if p <= 0 {
				continue
			}
			next := cloneLocal(local)
			next[off+j]++
			out = append(out, localAdd{local: next, prob: p})
		}
		return out

	case kindPriority:
		if c < 0 || c >= m.classes {
			return nil
		}
		next := cloneLocal(local)
		serving := int(local[m.classes]) - 1
		switch {
		case serving < 0:
			next[m.classes] = uint32(c + 1)
		case m.priority[c] < m.priority[serving]:
			next[serving]++
			next[m.classes] = uint32(c + 1)
		default:
			next[c]++
		}
		return []localAdd{{local: next, prob: 1}}
	}
	return nil
}

// addInitial adds a closed class's task to the initial state. A phase-type
// task starts in its first phase, which keeps the initial state deterministic;
// the stationary distribution does not depend on that choice when the chain is
// irreducible.
func (m *stationModel) addInitial(local []uint32, c int) ([]uint32, error) {
	switch m.kind {
	case kindPS, kindDelay:
		if c < 0 || c >= len(m.services) || m.services[c] == nil {
			return nil, fmt.Errorf("class %d has no service at station %q", c, m.name)
		}
		next := cloneLocal(local)
		next[m.phaseOff[c]]++
		return next, nil
	default:
		adds := m.add(local, c)
		if len(adds) == 0 {
			return nil, fmt.Errorf("class %d cannot be added to station %q", c, m.name)
		}
		return adds[0].local, nil
	}
}

type localEvent struct {
	next  []uint32
	rate  float64
	class int // -1 for a phase change, otherwise the class that departs
}

func (m *stationModel) events(local []uint32) []localEvent {
	switch m.kind {
	case kindFCFSSingle:
		n := int(local[0])
		if n == 0 {
			return nil
		}
		serving := min(n, m.servers)
		queued := n - serving
		var out []localEvent
		if m.service.sequential {
			for j := 0; j < m.service.phases-1; j++ {
				if p := local[1+j]; p > 0 {
					next := cloneLocal(local)
					next[1+j]--
					next[1+j+1]++
					out = append(out, localEvent{next: next, rate: float64(p) * m.service.rates[j], class: -1})
				}
			}
		}
		start := 0
		if m.service.sequential {
			start = m.service.phases - 1
		}
		for j := start; j < m.service.phases; j++ {
			if p := local[1+j]; p > 0 {
				next := cloneLocal(local)
				next[0]--
				next[1+j]--
				if queued > 0 {
					for k, prob := range m.service.start {
						if prob <= 0 {
							continue
						}
						entered := cloneLocal(next)
						entered[1+k]++
						out = append(out, localEvent{next: entered, rate: float64(p) * m.service.rates[j] * prob, class: m.single})
					}
					continue
				}
				out = append(out, localEvent{next: next, rate: float64(p) * m.service.rates[j], class: m.single})
			}
		}
		return out

	case kindFCFSMulti:
		queuedTotal := 0
		for d := 0; d < m.classes; d++ {
			queuedTotal += int(local[m.classes+d])
		}
		var out []localEvent
		for c := 0; c < m.classes; c++ {
			active := int(local[c])
			if active == 0 {
				continue
			}
			rate := float64(active) / m.mean
			if queuedTotal == 0 {
				next := cloneLocal(local)
				next[c]--
				out = append(out, localEvent{next: next, rate: rate, class: c})
				continue
			}
			for d := 0; d < m.classes; d++ {
				queued := int(local[m.classes+d])
				if queued == 0 {
					continue
				}
				next := cloneLocal(local)
				next[c]--
				next[d]++
				next[m.classes+d]--
				out = append(out, localEvent{next: next, rate: rate * float64(queued) / float64(queuedTotal), class: c})
			}
		}
		return out

	case kindFCFSOrder:
		n := int(local[0])
		if n == 0 {
			return nil
		}
		inService := min(n, m.servers)
		var out []localEvent
		for p := 0; p < inService; p++ {
			c := int(local[1+p])
			svc := m.services[c]
			if svc == nil {
				continue
			}
			ph := int(local[m.phaseBase+p])
			if ph < 0 || ph >= svc.phases {
				continue
			}
			if svc.sequential && ph < svc.phases-1 {
				next := cloneLocal(local)
				next[m.phaseBase+p] = uint32(ph + 1)
				out = append(out, localEvent{next: next, rate: svc.rates[ph], class: -1})
				continue
			}
			for _, entered := range m.removeAndEnter(local, p) {
				out = append(out, localEvent{next: entered.local, rate: svc.rates[ph] * entered.prob, class: c})
			}
		}
		return out

	case kindPS, kindDelay:
		n := m.total(local)
		if n == 0 {
			return nil
		}
		var out []localEvent
		for c, svc := range m.services {
			if svc == nil {
				continue
			}
			off := m.phaseOff[c]
			for j := 0; j < svc.phases; j++ {
				p := local[off+j]
				if p == 0 {
					continue
				}
				rate := float64(p) * svc.rates[j]
				if m.kind == kindPS {
					rate /= float64(n)
				}
				if svc.sequential && j < svc.phases-1 {
					next := cloneLocal(local)
					next[off+j]--
					next[off+j+1]++
					out = append(out, localEvent{next: next, rate: rate, class: -1})
				} else {
					next := cloneLocal(local)
					next[off+j]--
					out = append(out, localEvent{next: next, rate: rate, class: c})
				}
			}
		}
		return out

	case kindPriority:
		serving := int(local[m.classes]) - 1
		if serving < 0 {
			return nil
		}
		next := cloneLocal(local)
		next[m.classes] = 0
		best := -1
		for c := 0; c < m.classes; c++ {
			if local[c] == 0 {
				continue
			}
			if best < 0 || m.priority[c] < m.priority[best] {
				best = c
			}
		}
		if best >= 0 {
			next[best]--
			next[m.classes] = uint32(best + 1)
		}
		return []localEvent{{next: next, rate: m.prioMean[serving], class: serving}}
	}
	return nil
}

// removeAndEnter removes the in-service task at position p and, when a queued
// task remains, moves it into service. Its phase is chosen from the entering
// class's start distribution, so a hyperexponential entry yields one state per
// starting phase.
func (m *stationModel) removeAndEnter(local []uint32, p int) []localAdd {
	n := int(local[0])
	next := cloneLocal(local)
	next[0] = uint32(n - 1)
	for i := p; i < n-1; i++ {
		next[1+i] = local[1+i+1]
	}
	next[1+n-1] = 0
	for i := p; i < m.phaseSlots-1; i++ {
		next[m.phaseBase+i] = local[m.phaseBase+i+1]
	}
	if m.phaseSlots > 0 {
		next[m.phaseBase+m.phaseSlots-1] = 0
	}
	if n > m.servers {
		enteredClass := int(local[1+m.servers])
		svc := m.services[enteredClass]
		if svc == nil {
			return nil
		}
		position := m.servers - 1
		var out []localAdd
		for ph, prob := range svc.start {
			if prob <= 0 {
				continue
			}
			candidate := cloneLocal(next)
			candidate[m.phaseBase+position] = uint32(ph)
			out = append(out, localAdd{local: candidate, prob: prob})
		}
		return out
	}
	newInService := min(n-1, m.servers)
	for i := newInService; i < m.phaseSlots; i++ {
		next[m.phaseBase+i] = 0
	}
	return []localAdd{{local: next, prob: 1}}
}

func cloneLocal(local []uint32) []uint32 {
	out := make([]uint32, len(local))
	copy(out, local)
	return out
}

// chain is a resolved spec prepared for state enumeration.
type chain struct {
	r         *spec.Resolved
	stations  []*stationModel
	width     int
	caps      []int
	truncated []bool
	ordered   bool
}

const defaultMaxStates = 1_000_000

func newChain(r *spec.Resolved, opt spec.Options, forceOrder bool) (*chain, error) {
	b := &chain{r: r}
	for s := range r.Stations {
		m, err := newStationModel(r, s, forceOrder)
		if err != nil {
			return nil, fmt.Errorf("ctmc: %w", err)
		}
		b.stations = append(b.stations, m)
		if m.kind == kindFCFSOrder {
			b.ordered = true
		}
	}
	b.caps = make([]int, len(r.Stations))
	b.truncated = make([]bool, len(r.Stations))

	var refs []spec.Refusal
	for s := range r.Stations {
		st := &r.Stations[s]
		visitedOpen, visitedClosed := false, false
		firstOpen := ""
		for c := range r.Classes {
			if r.Classes[c].Visits[s] <= 0 {
				continue
			}
			if r.Classes[c].Open {
				visitedOpen = true
				if firstOpen == "" {
					firstOpen = r.Classes[c].Name
				}
			} else {
				visitedClosed = true
			}
		}
		if st.Capacity > 0 {
			if visitedClosed {
				return nil, refuse("ctmc", []spec.Refusal{{
					Element: "station " + st.Name,
					Reason:  "capacity on a station visited by a closed class is not supported",
				}})
			}
			b.caps[s] = st.Capacity
			continue
		}
		if !visitedOpen {
			continue
		}
		if opt.Truncation <= 0 {
			refs = append(refs, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  fmt.Sprintf("open class %q reaches it without a capacity; set Options.Truncation", firstOpen),
			})
			continue
		}
		b.caps[s] = opt.Truncation
		b.truncated[s] = true
	}
	if len(refs) > 0 {
		return nil, refuse("ctmc", refs)
	}

	offset := 0
	for s, m := range b.stations {
		if m.kind == kindFCFSOrder {
			maxTasks := b.caps[s]
			if maxTasks == 0 {
				for c := range r.Classes {
					if !r.Classes[c].Open && r.Classes[c].Visits[s] > 0 {
						maxTasks += r.Classes[c].Population
					}
				}
			}
			if maxTasks < 1 {
				return nil, fmt.Errorf("ctmc: station %q: ordered FCFS queue has no task bound", r.Stations[s].Name)
			}
			m.setOrderWidth(maxTasks)
		}
		m.offset = offset
		offset += m.width
	}
	b.width = offset
	return b, nil
}

func (b *chain) local(state []uint32, s int) []uint32 { return b.stations[s].local(state) }

func (b *chain) maxStatesError(maxStates int) error {
	msg := fmt.Sprintf("ctmc: state space exceeds MaxStates=%d", maxStates)
	if b.ordered {
		msg += "; queue order makes the state space grow exponentially"
	}
	return fmt.Errorf("%s", msg)
}

func (b *chain) full(state []uint32, s int) bool {
	cap := b.caps[s]
	return cap > 0 && b.stations[s].total(b.local(state, s)) >= cap
}

func (b *chain) initialState() ([]uint32, error) {
	state := make([]uint32, b.width)
	for c := range b.r.Classes {
		if b.r.Classes[c].Open {
			continue
		}
		s := b.r.Classes[c].Ref
		for i := 0; i < b.r.Classes[c].Population; i++ {
			if b.caps[s] > 0 && b.full(state, s) {
				return nil, fmt.Errorf("ctmc: station %q: truncation %d cannot hold closed class %q", b.r.Stations[s].Name, b.caps[s], b.r.Classes[c].Name)
			}
			local := b.local(state, s)
			next, err := b.stations[s].addInitial(local, c)
			if err != nil {
				return nil, fmt.Errorf("ctmc: %w", err)
			}
			copy(local, next)
		}
	}
	return state, nil
}

type edge struct {
	from, to int
	rate     float64
}

func stateKey(state []uint32) string {
	if len(state) == 0 {
		return ""
	}
	buf := make([]byte, 4*len(state))
	for i, v := range state {
		binary.LittleEndian.PutUint32(buf[4*i:], v)
	}
	return string(buf)
}

func cloneState(state []uint32) []uint32 {
	out := make([]uint32, len(state))
	copy(out, state)
	return out
}

func (b *chain) addEdge(from int, dest []uint32, rate float64, states *[][]uint32, index map[string]int, maxStates int, edges *[]edge) error {
	if rate <= 0 {
		return nil
	}
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		return fmt.Errorf("ctmc: transition rate %v is not finite", rate)
	}
	key := stateKey(dest)
	to, ok := index[key]
	if !ok {
		if len(*states) >= maxStates {
			return b.maxStatesError(maxStates)
		}
		to = len(*states)
		index[key] = to
		*states = append(*states, dest)
	}
	if to != from {
		*edges = append(*edges, edge{from: from, to: to, rate: rate})
	}
	return nil
}

// build enumerates the reachable states and returns a sparse generator.
func (b *chain) build(maxStates int) (*Generator, [][]uint32, error) {
	start, err := b.initialState()
	if err != nil {
		return nil, nil, err
	}
	states := [][]uint32{start}
	index := map[string]int{stateKey(start): 0}
	var edges []edge

	for from := 0; from < len(states); from++ {
		state := states[from]

		// Poisson arrivals of open classes.
		for c := range b.r.Classes {
			class := &b.r.Classes[c]
			if !class.Open {
				continue
			}
			for t := range b.r.Stations {
				p := class.Source[t]
				if p <= 0 {
					continue
				}
				if b.full(state, t) {
					continue // blocked; the self-loop is counted in the measures
				}
				adds := b.stations[t].add(b.local(state, t), c)
				if len(adds) == 0 {
					return nil, nil, fmt.Errorf("ctmc: station %q has no service for class %q", b.r.Stations[t].Name, class.Name)
				}
				for _, add := range adds {
					dest := cloneState(state)
					copy(b.local(dest, t), add.local)
					if err := b.addEdge(from, dest, class.Lambda*p*add.prob, &states, index, maxStates, &edges); err != nil {
						return nil, nil, err
					}
				}
			}
		}

		// Phase changes and service completions, with routing.
		for s := range b.r.Stations {
			model := b.stations[s]
			for _, ev := range model.events(b.local(state, s)) {
				base := cloneState(state)
				copy(b.local(base, s), ev.next)
				if ev.class < 0 {
					if err := b.addEdge(from, base, ev.rate, &states, index, maxStates, &edges); err != nil {
						return nil, nil, err
					}
					continue
				}
				c := ev.class
				class := &b.r.Classes[c]
				if exit := class.Exit[s]; exit > 0 {
					if !class.Open {
						return nil, nil, fmt.Errorf("ctmc: closed class %q can leave station %q", class.Name, b.r.Stations[s].Name)
					}
					if err := b.addEdge(from, base, ev.rate*exit, &states, index, maxStates, &edges); err != nil {
						return nil, nil, err
					}
				}
				for t := range b.r.Stations {
					p := class.P[s][t]
					if p <= 0 {
						continue
					}
					rate := ev.rate * p
					if b.full(base, t) {
						if !class.Open {
							return nil, nil, fmt.Errorf("ctmc: station %q: truncation leaves no room for closed class %q; increase Options.Truncation", b.r.Stations[t].Name, class.Name)
						}
						// The task left s and was lost at t; the departure
						// still changes the state.
						if err := b.addEdge(from, base, rate, &states, index, maxStates, &edges); err != nil {
							return nil, nil, err
						}
						continue
					}
					adds := b.stations[t].add(b.local(base, t), c)
					if len(adds) == 0 {
						return nil, nil, fmt.Errorf("ctmc: station %q has no service for class %q", b.r.Stations[t].Name, class.Name)
					}
					for _, add := range adds {
						dest := cloneState(base)
						copy(b.local(dest, t), add.local)
						if err := b.addEdge(from, dest, rate*add.prob, &states, index, maxStates, &edges); err != nil {
							return nil, nil, err
						}
					}
				}
			}
		}
	}

	g := New(len(states))
	for _, e := range edges {
		g.Add(e.from, e.to, e.rate)
	}
	return g, states, nil
}
