package spec

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Resolved is a validated spec with every parameter substituted and the
// traffic equations solved. Backends read only this type. Slices are
// indexed by class and station position in the spec file.
type Resolved struct {
	Name     string
	TimeUnit string
	// Params holds the effective parameter values, overrides applied.
	Params   map[string]float64
	Classes  []RClass
	Stations []RStation
}

// RClass is a resolved customer class.
type RClass struct {
	Name string
	Open bool
	// Arrival and Lambda (arrivals per time unit) are set for an open class.
	Arrival RDist
	Lambda  float64
	// Population and Ref (a station index) are set for a closed class;
	// Ref is -1 for an open class.
	Population int
	Ref        int
	// Source[s] is the probability an arriving task enters station s
	// (open classes only). P[s][t] is the probability a task leaving s goes
	// to t, and Exit[s] the probability it leaves the network.
	Source []float64
	P      [][]float64
	Exit   []float64
	// Visits[s] is the mean number of visits to station s per arrival
	// (open) or per visit to Ref (closed).
	Visits []float64
}

// RStation is a resolved station.
type RStation struct {
	Name string
	// Servers is the server count; 0 means infinite servers.
	Servers    int
	Discipline string
	// Capacity bounds tasks at the station, waiting plus in service;
	// 0 means unbounded.
	Capacity int
	// Service[c] is class c's service distribution, nil when class c is
	// not served here.
	Service []*RDist
	// Priority[c] is class c's priority (lower first); nil unless the
	// discipline is Priority.
	Priority []int
}

// RDist is a resolved distribution. Mean and SCV are filled for every kind,
// so a backend that needs only moments never inspects the kind.
type RDist struct {
	Kind     string
	Mean     float64
	SCV      float64 // squared coefficient of variation
	K        int     // Erlang phases
	Min, Max float64 // Uniform bounds
}

// SecondMoment returns E[X²] = Mean² (1 + SCV).
func (d RDist) SecondMoment() float64 { return d.Mean * d.Mean * (1 + d.SCV) }

// Demand returns class c's service demand at station s: visits times mean
// service time, in the spec's time unit. It is 0 where c is not served.
func (r *Resolved) Demand(c, s int) float64 {
	d := r.Stations[s].Service[c]
	if d == nil {
		return 0
	}
	return r.Classes[c].Visits[s] * d.Mean
}

// ValidationError lists every problem Resolve found, one per line.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "spec: invalid:\n  " + strings.Join(e.Problems, "\n  ")
}

type resolver struct {
	params   map[string]float64
	problems []string
}

func (r *resolver) fail(format string, args ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

func (r *resolver) num(where string, n Num) (float64, bool) {
	if n.Param != "" {
		v, ok := r.params[n.Param]
		if !ok {
			r.fail("%s: unknown parameter $%s", where, n.Param)
			return 0, false
		}
		return v, true
	}
	if math.IsNaN(n.Value) || math.IsInf(n.Value, 0) {
		r.fail("%s: %v is not a finite number", where, n.Value)
		return 0, false
	}
	return n.Value, true
}

func (r *resolver) count(where string, n Num, min int) (int, bool) {
	v, ok := r.num(where, n)
	if !ok {
		return 0, false
	}
	if v != math.Trunc(v) || v < float64(min) || v > math.MaxInt32 {
		r.fail("%s: %v must be a whole number of at least %d", where, v, min)
		return 0, false
	}
	return int(v), true
}

func (r *resolver) positive(where string, n *Num) (float64, bool) {
	if n == nil {
		r.fail("%s is required", where)
		return 0, false
	}
	v, ok := r.num(where, *n)
	if ok && v <= 0 {
		r.fail("%s: %v must be > 0", where, v)
		return 0, false
	}
	return v, ok
}

func (r *resolver) dist(where string, d Dist) (*RDist, bool) {
	out := &RDist{Kind: d.Kind}
	if d.Kind == Uniform {
		if d.Mean != nil || d.Rate != nil {
			r.fail("%s: uniform takes min and max, not mean or rate", where)
			return nil, false
		}
		if d.Min == nil || d.Max == nil {
			r.fail("%s: uniform needs min and max", where)
			return nil, false
		}
		lo, okLo := r.num(where+".min", *d.Min)
		hi, okHi := r.num(where+".max", *d.Max)
		if !okLo || !okHi {
			return nil, false
		}
		if lo < 0 || hi <= lo {
			r.fail("%s: uniform needs 0 <= min < max, got [%v, %v]", where, lo, hi)
			return nil, false
		}
		out.Min, out.Max = lo, hi
		out.Mean = (lo + hi) / 2
		out.SCV = (hi - lo) * (hi - lo) / 12 / (out.Mean * out.Mean)
		return out, true
	}
	if d.Min != nil || d.Max != nil {
		r.fail("%s: only uniform takes min and max", where)
		return nil, false
	}
	switch {
	case d.Mean != nil && d.Rate != nil:
		r.fail("%s: set mean or rate, not both", where)
		return nil, false
	case d.Mean != nil:
		m, ok := r.positive(where+".mean", d.Mean)
		if !ok {
			return nil, false
		}
		out.Mean = m
	case d.Rate != nil:
		rate, ok := r.positive(where+".rate", d.Rate)
		if !ok {
			return nil, false
		}
		out.Mean = 1 / rate
	default:
		r.fail("%s: mean or rate is required", where)
		return nil, false
	}
	if d.K != 0 && d.Kind != Erlang {
		r.fail("%s: only erlang takes k", where)
		return nil, false
	}
	if d.SCV != nil && d.Kind != HyperExp && d.Kind != Lognormal {
		r.fail("%s: only hyperexp and lognormal take scv", where)
		return nil, false
	}
	switch d.Kind {
	case Exp:
		out.SCV = 1
	case Det:
		out.SCV = 0
	case Erlang:
		if d.K < 1 {
			r.fail("%s: erlang needs k >= 1", where)
			return nil, false
		}
		out.K = d.K
		out.SCV = 1 / float64(d.K)
	case HyperExp, Lognormal:
		scv, ok := r.positive(where+".scv", d.SCV)
		if !ok {
			return nil, false
		}
		if d.Kind == HyperExp && scv <= 1 {
			r.fail("%s: hyperexp needs scv > 1, got %v", where, scv)
			return nil, false
		}
		out.SCV = scv
	default:
		r.fail("%s: unknown distribution %q (want exp, det, erlang, hyperexp, uniform or lognormal)", where, d.Kind)
		return nil, false
	}
	return out, true
}

// Resolve substitutes parameters (overrides replace the spec's values and
// must name existing parameters), validates the network, and solves each
// class's traffic equations. It reports every problem it finds in one
// *ValidationError.
func Resolve(s *Spec, overrides map[string]float64) (*Resolved, error) {
	r := &resolver{params: make(map[string]float64, len(s.Parameters))}
	for _, k := range sortedKeys(s.Parameters) {
		v := s.Parameters[k]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			r.fail("parameter $%s: %v is not a finite number", k, v)
		}
		r.params[k] = v
	}
	for _, k := range sortedKeys(overrides) {
		v := overrides[k]
		if _, ok := s.Parameters[k]; !ok {
			r.fail("override $%s: the spec has no such parameter", k)
			continue
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			r.fail("override $%s: %v is not a finite number", k, v)
			continue
		}
		r.params[k] = v
	}

	if s.Name == "" {
		r.fail("name is required")
	}
	if s.TimeUnit != "ms" && s.TimeUnit != "s" {
		r.fail("time_unit must be \"ms\" or \"s\", got %q", s.TimeUnit)
	}
	if len(s.Classes) == 0 {
		r.fail("at least one class is required")
	}
	if len(s.Stations) == 0 {
		r.fail("at least one station is required")
	}

	out := &Resolved{Name: s.Name, TimeUnit: s.TimeUnit, Params: r.params}
	classIdx := map[string]int{}
	stationIdx := map[string]int{}
	for i, st := range s.Stations {
		switch {
		case st.Name == "":
			r.fail("station %d: name is required", i)
		case st.Name == Source || st.Name == Sink:
			r.fail("station %q: %q is reserved for routing", st.Name, st.Name)
		case hasKey(stationIdx, st.Name):
			r.fail("station %q: duplicate name", st.Name)
		default:
			stationIdx[st.Name] = i
		}
	}
	for i, c := range s.Classes {
		switch {
		case c.Name == "":
			r.fail("class %d: name is required", i)
		case hasKey(classIdx, c.Name):
			r.fail("class %q: duplicate name", c.Name)
		default:
			classIdx[c.Name] = i
		}
	}
	if len(r.problems) > 0 {
		return nil, &ValidationError{Problems: r.problems}
	}

	nS, nC := len(s.Stations), len(s.Classes)
	for _, st := range s.Stations {
		where := fmt.Sprintf("station %q", st.Name)
		rs := RStation{Name: st.Name, Discipline: st.Discipline, Service: make([]*RDist, nC)}
		if rs.Discipline == "" {
			rs.Discipline = FCFS
		}
		switch rs.Discipline {
		case FCFS, PS, LCFSPR, Priority:
		default:
			r.fail("%s: unknown discipline %q (want fcfs, ps, lcfs-pr or priority)", where, st.Discipline)
		}
		rs.Servers, _ = r.count(where+".servers", st.Servers, 0)
		if st.Capacity != nil {
			rs.Capacity, _ = r.count(where+".capacity", *st.Capacity, 1)
			if rs.Servers > 0 && rs.Capacity > 0 && rs.Capacity < rs.Servers {
				r.fail("%s: capacity %d is below the %d servers", where, rs.Capacity, rs.Servers)
			}
		}
		for _, cn := range sortedKeys(st.Service) {
			c, ok := classIdx[cn]
			if !ok {
				r.fail("%s.service: unknown class %q", where, cn)
				continue
			}
			if d, ok := r.dist(fmt.Sprintf("%s.service[%q]", where, cn), st.Service[cn]); ok {
				rs.Service[c] = d
			}
		}
		if rs.Discipline == Priority {
			rs.Priority = make([]int, nC)
			for c, d := range rs.Service {
				if d == nil {
					continue
				}
				p, ok := st.Priority[s.Classes[c].Name]
				if !ok {
					r.fail("%s: priority discipline needs a priority for class %q", where, s.Classes[c].Name)
				}
				rs.Priority[c] = p
			}
		}
		for _, cn := range sortedKeys(st.Priority) {
			if rs.Discipline != Priority {
				r.fail("%s: priority is only valid with the priority discipline", where)
				break
			}
			if c, ok := classIdx[cn]; !ok || rs.Service[c] == nil {
				r.fail("%s.priority: class %q is not served here", where, cn)
			}
		}
		out.Stations = append(out.Stations, rs)
	}

	for _, cn := range sortedKeys(s.Routing) {
		if !hasKey(classIdx, cn) {
			r.fail("routing: unknown class %q", cn)
		}
	}
	for ci, c := range s.Classes {
		where := fmt.Sprintf("class %q", c.Name)
		rc := RClass{Name: c.Name, Ref: -1,
			Source: make([]float64, nS), P: newMatrix(nS), Exit: make([]float64, nS)}
		switch {
		case c.Arrival != nil && c.Population != nil:
			r.fail("%s: set arrival (open) or population (closed), not both", where)
		case c.Arrival != nil:
			rc.Open = true
			if d, ok := r.dist(where+".arrival", *c.Arrival); ok {
				rc.Arrival, rc.Lambda = *d, 1/d.Mean
			}
			if c.RefStation != "" {
				r.fail("%s: ref_station is only for closed classes", where)
			}
		case c.Population != nil:
			rc.Population, _ = r.count(where+".population", *c.Population, 1)
			ref, ok := stationIdx[c.RefStation]
			if !ok {
				r.fail("%s: a closed class needs ref_station naming a station, got %q", where, c.RefStation)
			}
			rc.Ref = ref
		default:
			r.fail("%s: set arrival (open) or population (closed)", where)
		}
		r.routing(where, ci, &rc, s.Routing[c.Name], hasKey(s.Routing, c.Name), stationIdx, out.Stations)
		out.Classes = append(out.Classes, rc)
	}
	if len(r.problems) > 0 {
		return nil, &ValidationError{Problems: r.problems}
	}

	for ci := range out.Classes {
		c := &out.Classes[ci]
		v, err := solveVisits(c, out.Stations)
		if err != nil {
			r.fail("class %q: %v", c.Name, err)
			continue
		}
		c.Visits = v
		for si, st := range out.Stations {
			if v[si] > 0 && st.Service[ci] == nil {
				r.fail("station %q: class %q visits it but has no service entry", st.Name, c.Name)
			}
		}
	}
	if len(r.problems) > 0 {
		return nil, &ValidationError{Problems: r.problems}
	}

	for si, st := range out.Stations {
		if st.Servers == 0 || st.Capacity > 0 {
			continue
		}
		var load float64
		for ci, c := range out.Classes {
			if c.Open {
				load += c.Lambda * out.Demand(ci, si)
			}
		}
		if load >= float64(st.Servers) {
			r.fail("station %q: open load %.4g is at or above its %d servers, so its queue grows without bound", st.Name, load, st.Servers)
		}
	}
	if len(r.problems) > 0 {
		return nil, &ValidationError{Problems: r.problems}
	}
	return out, nil
}

// routing fills rc.Source, rc.P and rc.Exit from one class's routing table
// and checks that every task can complete its path.
func (r *resolver) routing(where string, ci int, rc *RClass, rt Routing, present bool, stationIdx map[string]int, stations []RStation) {
	if !present {
		r.fail("%s: routing is required", where)
		return
	}
	hasRow := make([]bool, len(stations))
	for _, from := range sortedKeys(rt) {
		rowWhere := fmt.Sprintf("%s routing from %q", where, from)
		var row []float64
		switch {
		case from == Source:
			if !rc.Open {
				r.fail("%s: a closed class has no source", rowWhere)
				continue
			}
			row = rc.Source
		case from == Sink:
			r.fail("%s: sink has no outgoing routing", rowWhere)
			continue
		default:
			s, ok := stationIdx[from]
			if !ok {
				r.fail("%s: unknown station", rowWhere)
				continue
			}
			if stations[s].Service[ci] == nil {
				r.fail("%s: station has no service entry for this class", rowWhere)
			}
			hasRow[s] = true
			row = rc.P[s]
		}
		var sum float64
		for _, to := range sortedKeys(rt[from]) {
			p, ok := r.num(fmt.Sprintf("%s to %q", rowWhere, to), rt[from][to])
			if !ok {
				continue
			}
			if p < 0 || p > 1 {
				r.fail("%s to %q: probability %v must be in [0, 1]", rowWhere, to, p)
				continue
			}
			sum += p
			switch {
			case to == Sink:
				if !rc.Open {
					r.fail("%s: a closed class never reaches the sink", rowWhere)
					continue
				}
				if from == Source {
					r.fail("%s: source cannot route straight to sink", rowWhere)
					continue
				}
				rc.Exit[stationIdx[from]] += p
			case to == Source:
				r.fail("%s: nothing routes to source", rowWhere)
			default:
				t, ok := stationIdx[to]
				if !ok {
					r.fail("%s to %q: unknown station", rowWhere, to)
					continue
				}
				row[t] += p
			}
		}
		if math.Abs(sum-1) > 1e-9 {
			r.fail("%s: probabilities sum to %v, want 1", rowWhere, sum)
		}
	}
	if rc.Open && !hasKey(rt, Source) {
		r.fail("%s: an open class needs a routing row from source", where)
	}
	// A task routed to a station must be able to leave it.
	for s := range stations {
		if hasRow[s] {
			continue
		}
		in := rc.Source[s]
		for f := range stations {
			in += rc.P[f][s]
		}
		if in > 0 {
			r.fail("%s: tasks reach station %q but it has no routing row", where, stations[s].Name)
		}
	}
	if !rc.Open && rc.Ref >= 0 && !hasRow[rc.Ref] {
		r.fail("%s: ref_station %q has no routing row", where, stations[rc.Ref].Name)
	}
}

// solveVisits solves the traffic equations. Open: v = Source + vP, so v is
// visits per arrival. Closed: v = vP with v[Ref] = 1. It errors when some
// tasks can never leave (open) or the stations a class visits do not form a
// single cycle through Ref (closed).
func solveVisits(c *RClass, stations []RStation) ([]float64, error) {
	n := len(c.P)
	if c.Open {
		reach := reachable(n, c.Source, c.P, false)
		toSink := reachable(n, c.Exit, c.P, true)
		for s := 0; s < n; s++ {
			if reach[s] && !toSink[s] {
				return nil, fmt.Errorf("tasks reaching station %q can never leave the network", stations[s].Name)
			}
		}
		// (I - Pᵀ) v = Source
		a := newMatrix(n)
		b := make([]float64, n)
		for j := 0; j < n; j++ {
			a[j][j] = 1
			for i := 0; i < n; i++ {
				a[j][i] -= c.P[i][j]
			}
			b[j] = c.Source[j]
		}
		return solveLinear(a, b)
	}
	start := make([]float64, n)
	start[c.Ref] = 1
	reach := reachable(n, start, c.P, false)
	back := reachable(n, start, c.P, true)
	for s := 0; s < n; s++ {
		if reach[s] && !back[s] {
			return nil, fmt.Errorf("tasks reaching station %q never return to ref_station", stations[s].Name)
		}
	}
	// v_j = Σ_i v_i P_ij for j ≠ Ref, v_Ref = 1; unreached stations get 0.
	a := newMatrix(n)
	b := make([]float64, n)
	for j := 0; j < n; j++ {
		a[j][j] = 1
		if j == c.Ref {
			b[j] = 1
			continue
		}
		for i := 0; i < n; i++ {
			a[j][i] -= c.P[i][j]
		}
	}
	return solveLinear(a, b)
}

// reachable marks stations reachable from the nonzero entries of seed along
// P (or against P when reverse is true).
func reachable(n int, seed []float64, p [][]float64, reverse bool) []bool {
	seen := make([]bool, n)
	var stack []int
	for s := 0; s < n; s++ {
		if seed[s] > 0 {
			seen[s] = true
			stack = append(stack, s)
		}
	}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for v := 0; v < n; v++ {
			w := p[u][v]
			if reverse {
				w = p[v][u]
			}
			if w > 0 && !seen[v] {
				seen[v] = true
				stack = append(stack, v)
			}
		}
	}
	return seen
}

// solveLinear solves a x = b by Gaussian elimination with partial pivoting.
func solveLinear(a [][]float64, b []float64) ([]float64, error) {
	n := len(b)
	for col := 0; col < n; col++ {
		piv := col
		for row := col + 1; row < n; row++ {
			if math.Abs(a[row][col]) > math.Abs(a[piv][col]) {
				piv = row
			}
		}
		if math.Abs(a[piv][col]) < 1e-12 {
			return nil, fmt.Errorf("traffic equations are singular")
		}
		a[col], a[piv] = a[piv], a[col]
		b[col], b[piv] = b[piv], b[col]
		for row := col + 1; row < n; row++ {
			f := a[row][col] / a[col][col]
			for k := col; k < n; k++ {
				a[row][k] -= f * a[col][k]
			}
			b[row] -= f * b[col]
		}
	}
	x := make([]float64, n)
	for row := n - 1; row >= 0; row-- {
		sum := b[row]
		for k := row + 1; k < n; k++ {
			sum -= a[row][k] * x[k]
		}
		x[row] = sum / a[row][row]
		if x[row] < 0 && x[row] > -1e-12 {
			x[row] = 0
		}
	}
	return x, nil
}

func newMatrix(n int) [][]float64 {
	m := make([][]float64, n)
	for i := range m {
		m[i] = make([]float64, n)
	}
	return m
}

func hasKey[V any](m map[string]V, k string) bool {
	_, ok := m[k]
	return ok
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
