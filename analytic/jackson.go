package analytic

import (
	"fmt"
	"math"

	"github.com/lawRathod/queuesim/spec"
)

// Jackson solves an open product-form network exactly. It accepts FCFS
// stations with exponential service of one mean per station, single-server PS
// stations with any service distribution, and delay stations (servers 0).
// Every class must be open and no station may have a finite capacity.
type Jackson struct{}

var _ spec.Backend = Jackson{}

// Name identifies the backend.
func (Jackson) Name() string { return "jackson" }

// Check refuses closed classes, finite-capacity stations, and stations outside
// the product-form cases Jackson implements.
func (Jackson) Check(r *spec.Resolved) []spec.Refusal {
	var out []spec.Refusal
	for c := range r.Classes {
		if !r.Classes[c].Open {
			out = append(out, spec.Refusal{
				Element: "class " + r.Classes[c].Name,
				Reason:  "jackson's product form needs every class open",
			})
		} else if r.Classes[c].Arrival.Kind != spec.Exp {
			out = append(out, spec.Refusal{
				Element: "class " + r.Classes[c].Name,
				Reason:  "jackson needs Poisson (exp) arrivals, not " + r.Classes[c].Arrival.Kind,
			})
		}
	}
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Capacity > 0 {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "jackson does not handle a finite capacity",
			})
		}
		if st.Servers == 0 {
			continue // an infinite-server delay station
		}
		switch st.Discipline {
		case spec.FCFS:
			if reason := fcfsRefusal(r, s); reason != "" {
				out = append(out, spec.Refusal{Element: "station " + st.Name, Reason: reason})
			}
		case spec.PS:
			if st.Servers != 1 {
				out = append(out, spec.Refusal{
					Element: "station " + st.Name,
					Reason:  "PS needs one server (or servers 0 for a delay station)",
				})
			}
		default:
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "jackson does not support the " + st.Discipline + " discipline (want fcfs, ps or a delay station)",
			})
		}
	}
	return out
}

// fcfsRefusal returns why an FCFS station is outside the M/M/c case, or "".
// Classes with no visits are not served there and do not constrain the means.
func fcfsRefusal(r *spec.Resolved, s int) string {
	first := -1
	for c := range r.Classes {
		if r.Classes[c].Visits[s] <= 0 {
			continue
		}
		d := r.Stations[s].Service[c]
		if d == nil {
			return "FCFS needs a service distribution for class " + r.Classes[c].Name
		}
		if d.Kind != spec.Exp {
			return "FCFS needs exponential service with the same mean for every class (BCMP)"
		}
		if first < 0 {
			first = c
			continue
		}
		firstMean := r.Stations[s].Service[first].Mean
		if math.Abs(d.Mean-firstMean) > 1e-12*math.Max(1, math.Abs(firstMean)) {
			return "FCFS needs exponential service with the same mean for every class (BCMP)"
		}
	}
	return ""
}

// Solve applies the product-form results. Each FCFS station is an M/M/c queue
// at its total arrival rate; a PS station has L = ρ/(1−ρ); a delay station has
// L = λ_s times its mean service time. A station's L is split across classes by
// each class's share of the station load.
func (b Jackson) Solve(r *spec.Resolved, _ spec.Options) (*spec.Result, error) {
	if refs := b.Check(r); len(refs) > 0 {
		return nil, refuse(b.Name(), refs)
	}
	res := &spec.Result{Backend: b.Name(), Kind: spec.Exact}
	networkR := make([]float64, len(r.Classes))

	for s := range r.Stations {
		st := &r.Stations[s]
		loads := make([]float64, len(r.Classes))
		var total float64
		for c := range r.Classes {
			if r.Classes[c].Visits[s] <= 0 {
				continue
			}
			loads[c] = r.Classes[c].Lambda * r.Demand(c, s)
			total += loads[c]
		}

		var l float64
		switch {
		case st.Servers == 0:
			l = total
		case st.Discipline == spec.PS:
			if total >= 1 {
				return nil, fmt.Errorf("station %q: PS load %v is at or above 1", st.Name, total)
			}
			l = total / (1 - total)
		case st.Discipline == spec.FCFS:
			servers := float64(st.Servers)
			if total >= servers {
				return nil, fmt.Errorf("station %q: load %v is at or above %d servers", st.Name, total, st.Servers)
			}
			if total > 0 {
				l = total + erlangC(st.Servers, total)*total/(servers-total)
			}
		}

		if st.Servers > 0 {
			res.Measures = exact(res.Measures, st.Name, "", spec.Utilization, total/float64(st.Servers))
		}
		for c := range r.Classes {
			v := r.Classes[c].Visits[s]
			if v <= 0 {
				continue
			}
			rate := r.Classes[c].Lambda * v
			classL := 0.0
			if total > 0 {
				classL = l * loads[c] / total
			}
			classR := classL / rate
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.Throughput, rate)
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.QueueLen, classL)
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.ResponseTime, classR)
			networkR[c] += v * classR
		}
	}

	for c := range r.Classes {
		res.Measures = exact(res.Measures, "", r.Classes[c].Name, spec.ResponseTime, networkR[c])
		res.Measures = exact(res.Measures, "", r.Classes[c].Name, spec.Throughput, r.Classes[c].Lambda)
	}
	return res, nil
}

// erlangC returns the probability that an arrival waits in an M/M/c queue with
// offered load a < c. The Erlang B recurrence keeps the intermediate values
// bounded when c is large.
func erlangC(c int, a float64) float64 {
	if a == 0 || c <= 0 {
		return 0
	}
	b := 1.0
	for k := 1; k <= c; k++ {
		b = a * b / (float64(k) + a*b)
	}
	return float64(c) * b / (float64(c) - a*(1-b))
}
