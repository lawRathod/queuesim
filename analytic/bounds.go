package analytic

import (
	"math"

	"github.com/lawRathod/queuesim/spec"
)

// Bounds computes asymptotic operational bounds without assuming service
// distributions. It needs the open network's exact per-station utilization to
// bound each class's throughput, or one closed class's population and demands
// to bound its throughput and response time.
//
// Bound measures store the lower endpoint in Value and Lo; Hi is the upper
// endpoint. Exact utilization has Lo == Hi == Value.
type Bounds struct{}

// Name identifies the backend.
func (Bounds) Name() string { return "bounds" }

// Check refuses finite-capacity stations, priority scheduling, and anything
// other than one closed class or any number of open classes.
func (Bounds) Check(r *spec.Resolved) []spec.Refusal {
	var out []spec.Refusal
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Capacity > 0 {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "bounds do not cover a finite capacity",
			})
		}
		if st.Discipline == spec.Priority {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "bounds do not cover the priority discipline",
			})
		}
	}
	var open int
	var closed []*spec.RClass
	for c := range r.Classes {
		if r.Classes[c].Open {
			open++
		} else {
			closed = append(closed, &r.Classes[c])
		}
	}
	for i := 1; i < len(closed); i++ {
		out = append(out, spec.Refusal{
			Element: "class " + closed[i].Name,
			Reason:  "bounds handle at most one closed class",
		})
	}
	if open > 0 && len(closed) > 0 {
		out = append(out, spec.Refusal{
			Element: "class " + closed[0].Name,
			Reason:  "bounds cannot mix open and closed classes",
		})
	}
	return out
}

// Solve reports bounds for r. Open classes get exact per-station utilization
// and a network throughput and response-time interval. A single closed class
// gets network throughput and response-time intervals.
func (b Bounds) Solve(r *spec.Resolved, _ spec.Options) (*spec.Result, error) {
	if refs := b.Check(r); len(refs) > 0 {
		return nil, refuse(b.Name(), refs)
	}
	res := &spec.Result{Backend: b.Name(), Kind: spec.Bound}

	closed := -1
	for c := range r.Classes {
		if !r.Classes[c].Open {
			closed = c
		}
	}
	if closed >= 0 {
		solveClosedBounds(r, closed, res)
		return res, nil
	}

	// U_s = Σ_c λ_c D_cs / c_s is exact; its maximum sets how far every
	// class's arrival rate can grow before some station saturates.
	var maxU float64
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Servers == 0 {
			continue
		}
		u := openLoad(r, s) / float64(st.Servers)
		res.Measures = exact(res.Measures, st.Name, "", spec.Utilization, u)
		if u > maxU {
			maxU = u
		}
	}
	for c := range r.Classes {
		class := &r.Classes[c]
		var demand float64
		for s := range r.Stations {
			demand += r.Demand(c, s)
		}
		res.Measures = bound(res.Measures, "", class.Name, spec.ResponseTime, demand, math.Inf(1))
		hi := math.Inf(1)
		if maxU > 0 {
			hi = class.Lambda / maxU
		}
		res.Measures = bound(res.Measures, "", class.Name, spec.Throughput, class.Lambda, hi)
	}
	return res, nil
}

// solveClosedBounds applies the asymptotic bounds for one closed class. Z is
// the demand at delay stations, D the demand at queueing stations, and Dmax
// the largest per-server demand at a queueing station.
func solveClosedBounds(r *spec.Resolved, c int, res *spec.Result) {
	class := &r.Classes[c]
	n := float64(class.Population)
	var z, d, dmax float64
	for s := range r.Stations {
		demand := r.Demand(c, s)
		if r.Stations[s].Servers == 0 {
			z += demand
			continue
		}
		d += demand
		if perServer := demand / float64(r.Stations[s].Servers); perServer > dmax {
			dmax = perServer
		}
	}
	xLo := n / (n*d + z)
	xHi := n / (d + z)
	if dmax > 0 {
		xHi = math.Min(xHi, 1/dmax)
	}
	rLo := math.Max(d, n*dmax-z)
	rHi := n * d
	res.Measures = bound(res.Measures, "", class.Name, spec.ResponseTime, rLo, rHi)
	res.Measures = bound(res.Measures, "", class.Name, spec.Throughput, xLo, xHi)
}
