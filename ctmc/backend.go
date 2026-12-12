package ctmc

import (
	"fmt"
	"math"
	"strings"

	"github.com/lawRathod/queuesim/spec"
)

// Backend analyzes a resolved spec by building and solving its CTMC. It
// supports FCFS stations with one server count, single-server PS stations,
// delay stations, and single-server preemptive priority with exponential
// service. FCFS serves one class with exp, erlang or hyperexp service, or
// several classes when every served class has exponential service of one mean.
type Backend struct{}

var _ spec.Backend = Backend{}

// Name identifies the backend.
func (Backend) Name() string { return "ctmc" }

// Check refuses stations outside the phase-type cases the CTMC represents.
// It does not depend on Options, so the truncation requirement for an open
// station with no capacity is reported by Solve instead.
func (Backend) Check(r *spec.Resolved) []spec.Refusal {
	var out []spec.Refusal
	for c := range r.Classes {
		if r.Classes[c].Open && r.Classes[c].Arrival.Kind != spec.Exp {
			out = append(out, spec.Refusal{
				Element: "class " + r.Classes[c].Name,
				Reason:  "the ctmc needs Poisson (exp) arrivals, not " + r.Classes[c].Arrival.Kind,
			})
		}
	}
	for s := range r.Stations {
		st := &r.Stations[s]
		visiting := visitingClasses(r, s)
		if st.Capacity > 0 {
			for _, c := range visiting {
				if !r.Classes[c].Open {
					out = append(out, spec.Refusal{
						Element: "station " + st.Name,
						Reason:  fmt.Sprintf("capacity on a station visited by closed class %q is not supported", r.Classes[c].Name),
					})
					break
				}
			}
		}

		if st.Servers == 0 {
			out = append(out, phaseRefusals(r, s, visiting)...)
			continue
		}

		switch st.Discipline {
		case spec.FCFS:
			if len(visiting) <= 1 {
				out = append(out, phaseRefusals(r, s, visiting)...)
				continue
			}
			if reason := fcfsMultiRefusal(r, s, visiting); reason != "" {
				out = append(out, spec.Refusal{Element: "station " + st.Name, Reason: reason})
			}
		case spec.PS:
			if st.Servers != 1 {
				out = append(out, spec.Refusal{
					Element: "station " + st.Name,
					Reason:  "ps needs one server (or servers 0 for a delay station)",
				})
			}
			out = append(out, phaseRefusals(r, s, visiting)...)
		case spec.Priority:
			if st.Servers != 1 {
				out = append(out, spec.Refusal{
					Element: "station " + st.Name,
					Reason:  "priority needs one server",
				})
			}
			for _, c := range visiting {
				d := st.Service[c]
				if d == nil || d.Kind != spec.Exp {
					kind := "missing"
					if d != nil {
						kind = d.Kind
					}
					out = append(out, spec.Refusal{
						Element: "station " + st.Name,
						Reason:  fmt.Sprintf("priority needs exponential service (class %q has %s)", r.Classes[c].Name, kind),
					})
					break
				}
			}
		case spec.LCFSPR:
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "lcfs-pr is not supported (want fcfs, ps, priority or a delay station)",
			})
		default:
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  fmt.Sprintf("discipline %q is not supported", st.Discipline),
			})
		}
	}
	return out
}

// phaseRefusals names every served class whose distribution has no phase
// representation in the CTMC.
func phaseRefusals(r *spec.Resolved, s int, visiting []int) []spec.Refusal {
	var out []spec.Refusal
	for _, c := range visiting {
		d := r.Stations[s].Service[c]
		if d == nil {
			out = append(out, spec.Refusal{
				Element: "station " + r.Stations[s].Name,
				Reason:  fmt.Sprintf("class %q has no service distribution", r.Classes[c].Name),
			})
			continue
		}
		switch d.Kind {
		case spec.Exp, spec.Erlang, spec.HyperExp:
		default:
			out = append(out, spec.Refusal{
				Element: "station " + r.Stations[s].Name,
				Reason:  fmt.Sprintf("class %q has %s service; the ctmc needs exp, erlang or hyperexp", r.Classes[c].Name, d.Kind),
			})
		}
	}
	return out
}

// fcfsMultiRefusal returns why several classes cannot share an FCFS station,
// or "" when they all have exponential service of one mean.
func fcfsMultiRefusal(r *spec.Resolved, s int, visiting []int) string {
	mean := r.Stations[s].Service[visiting[0]].Mean
	for _, c := range visiting {
		d := r.Stations[s].Service[c]
		if d == nil || d.Kind != spec.Exp {
			return "multiclass FCFS needs queue order, not yet supported"
		}
		if math.Abs(d.Mean-mean) > 1e-12*math.Max(1, math.Abs(mean)) {
			return "multiclass FCFS needs queue order, not yet supported"
		}
	}
	return ""
}

// Solve builds the CTMC and returns its stationary measures. Options.MaxStates
// caps the reachable state count (0 means 1,000,000), and Options.Truncation
// caps each unbounded station reached by an open class (0 refuses such a spec).
func (b Backend) Solve(r *spec.Resolved, opt spec.Options) (*spec.Result, error) {
	res, _, err := b.solve(r, opt)
	return res, err
}

func (b Backend) solve(r *spec.Resolved, opt spec.Options) (*spec.Result, int, error) {
	if r == nil {
		return nil, 0, fmt.Errorf("ctmc: nil resolved spec")
	}
	if refs := b.Check(r); len(refs) > 0 {
		return nil, 0, refuse(b.Name(), refs)
	}
	if opt.Truncation < 0 {
		return nil, 0, fmt.Errorf("ctmc: Options.Truncation must be >= 0")
	}
	maxStates := opt.MaxStates
	if maxStates <= 0 {
		maxStates = defaultMaxStates
	}
	c, err := newChain(r, opt)
	if err != nil {
		return nil, 0, err
	}
	gen, states, err := c.build(maxStates)
	if err != nil {
		return nil, 0, err
	}
	sol, err := gen.Stationary()
	if err != nil {
		return nil, 0, fmt.Errorf("ctmc: %w", err)
	}
	res, err := c.result(states, sol.Prob)
	if err != nil {
		return nil, 0, err
	}
	return res, len(states), nil
}

// result turns a stationary distribution into spec measures. Measures follow
// station and class order: utilization, then each served class's throughput,
// queue_len and response_time, then blocking for a declared capacity; network
// response_time and throughput come last for each class.
func (b *chain) result(states [][]uint32, prob []float64) (*spec.Result, error) {
	r := b.r
	nS, nC := len(r.Stations), len(r.Classes)
	queue := make([][]float64, nS)
	throughput := make([][]float64, nS)
	rates := make([][]float64, nS)
	for s := range queue {
		queue[s] = make([]float64, nC)
		throughput[s] = make([]float64, nC)
		rates[s] = make([]float64, nC)
	}
	busy := make([]float64, nS)
	attempt := make([]float64, nS)
	lost := make([]float64, nS)
	var truncMass float64
	truncated := false
	for _, t := range b.truncated {
		truncated = truncated || t
	}

	for i, state := range states {
		pi := prob[i]
		if pi == 0 {
			continue
		}
		for s := range b.stations {
			local := b.local(state, s)
			busy[s] += pi * float64(b.stations[s].busy(local))
			for c := 0; c < nC; c++ {
				rates[s][c] = 0
				if r.Classes[c].Visits[s] <= 0 {
					continue
				}
				queue[s][c] += pi * float64(b.stations[s].count(local, c))
				rate := b.stations[s].completionRate(local, c)
				rates[s][c] = rate
				throughput[s][c] += pi * rate
			}
		}
		if truncated {
			for s := range b.stations {
				if b.truncated[s] && b.stations[s].total(b.local(state, s)) >= b.caps[s] {
					truncMass += pi
					break
				}
			}
		}

		// External open arrivals attempt to enter their source station.
		for c := range r.Classes {
			class := &r.Classes[c]
			if !class.Open {
				continue
			}
			for t := 0; t < nS; t++ {
				p := class.Source[t]
				if p <= 0 {
					continue
				}
				rate := class.Lambda * p
				attempt[t] += pi * rate
				if b.full(state, t) {
					lost[t] += pi * rate
				}
			}
		}
		// Routed tasks attempt to enter their next station. A task routed
		// back to the station it just left always finds room: it released one
		// slot before the attempt.
		for s := 0; s < nS; s++ {
			for c := 0; c < nC; c++ {
				rate := rates[s][c]
				if rate <= 0 {
					continue
				}
				for t := 0; t < nS; t++ {
					p := r.Classes[c].P[s][t]
					if p <= 0 {
						continue
					}
					rr := rate * p
					attempt[t] += pi * rr
					if t != s && b.full(state, t) {
						lost[t] += pi * rr
					}
				}
			}
		}
	}

	res := &spec.Result{Backend: "ctmc", Kind: spec.Exact}
	add := func(station, class, name string, v float64) error {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("ctmc: %s %s/%s is %v", name, station, class, v)
		}
		res.Measures = exact(res.Measures, station, class, name, v)
		return nil
	}
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Servers > 0 {
			if err := add(st.Name, "", spec.Utilization, busy[s]/float64(st.Servers)); err != nil {
				return nil, err
			}
		}
		for c := range r.Classes {
			class := &r.Classes[c]
			if class.Visits[s] <= 0 {
				continue
			}
			x := throughput[s][c]
			l := queue[s][c]
			if err := add(st.Name, class.Name, spec.Throughput, x); err != nil {
				return nil, err
			}
			if err := add(st.Name, class.Name, spec.QueueLen, l); err != nil {
				return nil, err
			}
			var rt float64
			if x > 0 {
				rt = l / x
			}
			if err := add(st.Name, class.Name, spec.ResponseTime, rt); err != nil {
				return nil, err
			}
		}
		if st.Capacity > 0 {
			var blocking float64
			if attempt[s] > 0 {
				blocking = lost[s] / attempt[s]
			}
			if err := add(st.Name, "", spec.Blocking, blocking); err != nil {
				return nil, err
			}
		}
	}

	for c := range r.Classes {
		class := &r.Classes[c]
		var networkX, networkR float64
		if class.Open {
			var total float64
			for s := range r.Stations {
				total += queue[s][c]
				networkX += throughput[s][c] * class.Exit[s]
			}
			if networkX > 0 {
				networkR = total / networkX
			}
		} else {
			networkX = throughput[class.Ref][c]
			for s := range r.Stations {
				if r.Stations[s].Servers == 0 || class.Visits[s] <= 0 {
					continue
				}
				x := throughput[s][c]
				if x > 0 {
					networkR += class.Visits[s] * queue[s][c] / x
				}
			}
		}
		if err := add("", class.Name, spec.ResponseTime, networkR); err != nil {
			return nil, err
		}
		if err := add("", class.Name, spec.Throughput, networkX); err != nil {
			return nil, err
		}
	}

	if truncated {
		res.Notes = append(res.Notes, fmt.Sprintf(
			"truncation boundary: mass at the truncation boundary = %.6g (probability any truncated station is full)",
			truncMass))
	}
	return res, nil
}

func exact(ms []spec.Measure, station, class, name string, v float64) []spec.Measure {
	return append(ms, spec.Measure{Station: station, Class: class, Name: name, Value: v, Lo: v, Hi: v})
}

func refuse(backend string, refs []spec.Refusal) error {
	var b strings.Builder
	b.WriteString(backend)
	b.WriteString(": refuses ")
	for i, ref := range refs {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(ref.Element)
		b.WriteString(": ")
		b.WriteString(ref.Reason)
	}
	return fmt.Errorf("%s", b.String())
}
