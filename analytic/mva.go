package analytic

import (
	"fmt"

	"github.com/lawRathod/queuesim/spec"
)

// MVA solves a closed product-form network exactly by mean value analysis. It
// accepts FCFS stations whose served classes share one exponential mean,
// single-server PS stations with any service distribution, and delay stations
// (servers 0). One closed class may use FCFS stations with several servers;
// with two or more closed classes every queueing station must have one server.
type MVA struct{}

var _ spec.Backend = MVA{}

// Name identifies the backend.
func (MVA) Name() string { return "mva" }

// Check refuses open classes, finite-capacity stations, priority and LCFS-PR
// scheduling, FCFS stations outside the M/M/c product form, PS stations with
// several servers, and several servers at a station shared by two or more
// closed classes.
func (MVA) Check(r *spec.Resolved) []spec.Refusal {
	var out []spec.Refusal
	closed := 0
	for c := range r.Classes {
		if r.Classes[c].Open {
			out = append(out, spec.Refusal{
				Element: "class " + r.Classes[c].Name,
				Reason:  "mva needs every class closed",
			})
			continue
		}
		closed++
	}
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Capacity > 0 {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "mva does not handle a finite capacity",
			})
		}
		if st.Servers == 0 {
			continue // a delay station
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
				Reason:  "mva does not support the " + st.Discipline + " discipline (want fcfs, ps or a delay station)",
			})
		}
		if closed > 1 && st.Servers > 1 {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "mva does not handle more than one server per station with two or more closed classes",
			})
		}
	}
	return out
}

// mvaMaxLattice is the largest population lattice MVA will enumerate.
const mvaMaxLattice = 10_000_000

// Solve applies exact mean value analysis. With one closed class, a station
// with several servers is load dependent and uses its marginal queue-length
// distribution. With several closed classes, the populations form a lattice
// and each point reuses the queue lengths one class short of it.
func (b MVA) Solve(r *spec.Resolved, _ spec.Options) (*spec.Result, error) {
	if refs := b.Check(r); len(refs) > 0 {
		return nil, refuse(b.Name(), refs)
	}
	if !mvaLatticeFits(r) {
		return nil, fmt.Errorf("mva: the population lattice has more than 10 million points")
	}
	var ans *mvaAnswer
	if len(r.Classes) == 1 {
		ans = solveMVASingle(r)
	} else {
		ans = solveMVAMulti(r)
	}

	res := &spec.Result{Backend: b.Name(), Kind: spec.Exact}
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Servers > 0 {
			var load float64
			for c := range r.Classes {
				load += ans.x[c] * r.Demand(c, s)
			}
			res.Measures = exact(res.Measures, st.Name, "", spec.Utilization, load/float64(st.Servers))
		}
		for c := range r.Classes {
			if r.Classes[c].Visits[s] <= 0 {
				continue
			}
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.Throughput, ans.x[c]*r.Classes[c].Visits[s])
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.QueueLen, ans.queue[c][s])
			res.Measures = exact(res.Measures, st.Name, r.Classes[c].Name, spec.ResponseTime, ans.residence[c][s])
		}
	}
	for c := range r.Classes {
		var networkR float64
		for s := range r.Stations {
			if r.Stations[s].Servers == 0 || r.Classes[c].Visits[s] <= 0 {
				continue
			}
			networkR += r.Classes[c].Visits[s] * ans.residence[c][s]
		}
		res.Measures = exact(res.Measures, "", r.Classes[c].Name, spec.ResponseTime, networkR)
		res.Measures = exact(res.Measures, "", r.Classes[c].Name, spec.Throughput, ans.x[c])
	}
	return res, nil
}

// mvaLatticeFits reports whether the product of (population + 1) fits the
// enumeration limit without overflowing.
func mvaLatticeFits(r *spec.Resolved) bool {
	points := 1
	for c := range r.Classes {
		n := r.Classes[c].Population + 1
		if points > mvaMaxLattice/n {
			return false
		}
		points *= n
	}
	return true
}

// mvaAnswer holds one solution. x is per class per visit to its Ref station;
// queue and residence are indexed by class then station, with residence per
// visit.
type mvaAnswer struct {
	x         []float64
	queue     [][]float64
	residence [][]float64
}

func newMVAAnswer(classes, stations int) *mvaAnswer {
	a := &mvaAnswer{
		x:         make([]float64, classes),
		queue:     make([][]float64, classes),
		residence: make([][]float64, classes),
	}
	for c := range a.queue {
		a.queue[c] = make([]float64, stations)
		a.residence[c] = make([]float64, stations)
	}
	return a
}

// solveMVASingle runs single-class MVA. probs[s][j] is the probability that
// station s holds j tasks with one fewer than the current population in the
// network. A station with c servers serves at rate min(j, c)/mean.
func solveMVASingle(r *spec.Resolved) *mvaAnswer {
	class := &r.Classes[0]
	n := class.Population
	stations := len(r.Stations)
	ans := newMVAAnswer(1, stations)
	probs := make([][]float64, stations)
	residence := make([]float64, stations)
	queue := make([]float64, stations)
	for s := range probs {
		probs[s] = []float64{1}
	}
	var throughput float64
	for k := 1; k <= n; k++ {
		for s := range r.Stations {
			visits := class.Visits[s]
			if visits <= 0 {
				residence[s] = 0
				continue
			}
			st := &r.Stations[s]
			mean := st.Service[0].Mean
			if st.Servers == 0 {
				residence[s] = mean
				continue
			}
			if st.Servers == 1 {
				residence[s] = mean * (1 + queue[s])
				continue
			}
			var sum float64
			for j := 0; j < k; j++ {
				served := j + 1
				if served > st.Servers {
					served = st.Servers
				}
				sum += probs[s][j] * float64(j+1) * mean / float64(served)
			}
			residence[s] = sum
		}
		var total float64
		for s := range r.Stations {
			total += class.Visits[s] * residence[s]
		}
		throughput = float64(k) / total
		for s := range r.Stations {
			visits := class.Visits[s]
			if visits <= 0 {
				queue[s] = 0
				continue
			}
			st := &r.Stations[s]
			mean := st.Service[0].Mean
			if st.Servers == 0 {
				queue[s] = throughput * visits * mean
				continue
			}
			if st.Servers == 1 {
				queue[s] = throughput * visits * residence[s]
				continue
			}
			next := make([]float64, k+1)
			var mass float64
			for j := 1; j <= k; j++ {
				served := j
				if served > st.Servers {
					served = st.Servers
				}
				next[j] = throughput * visits * mean / float64(served) * probs[s][j-1]
				mass += next[j]
			}
			next[0] = 1 - mass
			probs[s] = next
			var l float64
			for j := 1; j <= k; j++ {
				l += float64(j) * next[j]
			}
			queue[s] = l
		}
	}
	ans.x[0] = throughput
	for s := range r.Stations {
		ans.queue[0][s] = queue[s]
		ans.residence[0][s] = residence[s]
	}
	return ans
}

// solveMVAMulti runs multiclass MVA over the population lattice. Every
// queueing station has one server, so a class-c arrival sees the total queue
// length at the station in the state with one class-c task removed.
func solveMVAMulti(r *spec.Resolved) *mvaAnswer {
	k := len(r.Classes)
	stations := len(r.Stations)
	ans := newMVAAnswer(k, stations)
	pop := make([]int, k)
	stride := make([]int, k)
	points := 1
	total := 0
	for c := range r.Classes {
		pop[c] = r.Classes[c].Population
		stride[c] = points
		points *= pop[c] + 1
		total += pop[c]
	}
	remaining := make([]int, k)
	for c := k - 1; c >= 0; c-- {
		remaining[c] = pop[c]
		if c+1 < k {
			remaining[c] += remaining[c+1]
		}
	}

	// Layer 0 holds the empty population; its queue lengths are all zero.
	prevIndex := map[uint64]int{0: 0}
	prevQueue := make([]float64, stations)
	vec := make([]int, k)
	residence := make([]float64, stations)
	for population := 1; population <= total; population++ {
		curIndex := make(map[uint64]int)
		curQueue := make([]float64, 0)
		var walk func(c, left int, key uint64)
		walk = func(c, left int, key uint64) {
			if c == k-1 {
				vec[c] = left
				at := key + uint64(left)*uint64(stride[c])
				idx := len(curQueue) / stations
				curIndex[at] = idx
				base := idx * stations
				curQueue = append(curQueue, make([]float64, stations)...)
				queue := curQueue[base : base+stations]
				for class := 0; class < k; class++ {
					nc := vec[class]
					if nc == 0 {
						continue
					}
					pred := at - uint64(stride[class])
					pbase := prevIndex[pred] * stations
					var denom float64
					for s := range r.Stations {
						visits := r.Classes[class].Visits[s]
						if visits <= 0 {
							residence[s] = 0
							continue
						}
						mean := r.Stations[s].Service[class].Mean
						if r.Stations[s].Servers == 0 {
							residence[s] = mean
						} else {
							residence[s] = mean * (1 + prevQueue[pbase+s])
						}
						denom += visits * residence[s]
					}
					x := float64(nc) / denom
					if population == total {
						ans.x[class] = x
					}
					for s := range r.Stations {
						visits := r.Classes[class].Visits[s]
						if visits <= 0 {
							continue
						}
						l := x * visits * residence[s]
						queue[s] += l
						if population == total {
							ans.queue[class][s] = l
							ans.residence[class][s] = residence[s]
						}
					}
				}
				return
			}
			lo := 0
			if left > remaining[c+1] {
				lo = left - remaining[c+1]
			}
			hi := pop[c]
			if left < hi {
				hi = left
			}
			for v := hi; v >= lo; v-- {
				vec[c] = v
				walk(c+1, left-v, key+uint64(v)*uint64(stride[c]))
			}
		}
		walk(0, population, 0)
		prevIndex = curIndex
		prevQueue = curQueue
	}
	return ans
}
