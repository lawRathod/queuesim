// Package analyze runs every backend that accepts a spec and cross-checks
// their answers. Two results for the same station, class and measure are
// compared by kind:
//
//   - exact against exact: equal within the relative tolerance;
//   - exact against a bound or estimate: inside its interval;
//   - estimate against a bound: the intervals overlap.
//
// Estimates are not compared with each other. At 95% confidence about one in
// twenty exact-against-estimate comparisons fails by chance, so a report
// gives the number of comparisons beside the flags.
package analyze

import (
	"math"

	"github.com/lawRathod/queuesim/analytic"
	"github.com/lawRathod/queuesim/ctmc"
	"github.com/lawRathod/queuesim/spec"
	"github.com/lawRathod/queuesim/spec/simulate"
)

// DefaultTolerance is the relative tolerance for exact-against-exact
// comparisons and for the edges of bound intervals.
const DefaultTolerance = 1e-6

// Backends returns every backend in report order: the cheap analytic ones
// first, simulation last.
func Backends() []spec.Backend {
	return []spec.Backend{analytic.Bounds{}, analytic.Jackson{}, analytic.MVA{}, ctmc.Backend{}, simulate.Backend{}}
}

// Report is the outcome of running backends on one resolved spec.
type Report struct {
	// Results holds the backends that solved the spec, in backend order.
	Results []*spec.Result
	// Skipped holds the backends that refused the spec or failed.
	Skipped []Skip
	// Comparisons counts the measure pairs compared; Flags lists the ones
	// that disagree.
	Comparisons int
	Flags       []Flag
}

// Skip is a backend that produced no result: Refusals from its Check, or
// Err from Solve.
type Skip struct {
	Backend  string
	Refusals []spec.Refusal
	Err      error
}

// Flag is one comparison that failed.
type Flag struct {
	Station, Class, Measure string
	A, B                    Side
}

// Side is one backend's answer in a Flag.
type Side struct {
	Backend       string
	Kind          spec.Kind
	Value, Lo, Hi float64
}

// Run checks r with each backend, solves it with every backend that accepts
// it, and compares the results. tol is the relative tolerance; 0 means
// DefaultTolerance.
func Run(r *spec.Resolved, backends []spec.Backend, opt spec.Options, tol float64) *Report {
	rep := &Report{}
	for _, b := range backends {
		if refs := b.Check(r); len(refs) > 0 {
			rep.Skipped = append(rep.Skipped, Skip{Backend: b.Name(), Refusals: refs})
			continue
		}
		res, err := b.Solve(r, opt)
		if err != nil {
			rep.Skipped = append(rep.Skipped, Skip{Backend: b.Name(), Err: err})
			continue
		}
		rep.Results = append(rep.Results, res)
	}
	rep.Comparisons, rep.Flags = Compare(rep.Results, tol)
	return rep
}

type key struct{ station, class, name string }

// Compare cross-checks every pair of results on the measures they share and
// returns how many pairs it compared and the ones that disagree, in the order
// of the first result's measures. tol is the relative tolerance; 0 means
// DefaultTolerance.
func Compare(results []*spec.Result, tol float64) (int, []Flag) {
	if tol == 0 {
		tol = DefaultTolerance
	}
	var n int
	var flags []Flag
	for i := range results {
		for j := i + 1; j < len(results); j++ {
			a, b := results[i], results[j]
			byKey := make(map[key]spec.Measure, len(b.Measures))
			for _, m := range b.Measures {
				byKey[key{m.Station, m.Class, m.Name}] = m
			}
			for _, ma := range a.Measures {
				mb, ok := byKey[key{ma.Station, ma.Class, ma.Name}]
				if !ok {
					continue
				}
				agree, compared := agrees(a.Kind, ma, b.Kind, mb, tol)
				if !compared {
					continue
				}
				n++
				if !agree {
					flags = append(flags, Flag{
						Station: ma.Station, Class: ma.Class, Measure: ma.Name,
						A: Side{a.Backend, a.Kind, ma.Value, ma.Lo, ma.Hi},
						B: Side{b.Backend, b.Kind, mb.Value, mb.Lo, mb.Hi},
					})
				}
			}
		}
	}
	return n, flags
}

// agrees compares two measures by their kinds. compared is false for a pair
// the rules do not cover: two estimates, or two bounds.
func agrees(ka spec.Kind, a spec.Measure, kb spec.Kind, b spec.Measure, tol float64) (agree, compared bool) {
	if rank(ka) > rank(kb) {
		ka, a, kb, b = kb, b, ka, a
	}
	switch {
	case ka == spec.Exact && kb == spec.Exact:
		return near(a.Value, b.Value, tol), true
	case ka == spec.Exact && kb == spec.Bound:
		return inside(a.Value, b.Lo, b.Hi, tol), true
	case ka == spec.Exact && kb == spec.Estimate:
		// A confidence interval has no tolerance: it already is the
		// uncertainty.
		return a.Value >= b.Lo && a.Value <= b.Hi, true
	case ka == spec.Bound && kb == spec.Estimate:
		return b.Hi >= a.Lo-slack(a.Lo, tol) && b.Lo <= a.Hi+slack(a.Hi, tol), true
	}
	return false, false
}

func rank(k spec.Kind) int {
	switch k {
	case spec.Exact:
		return 0
	case spec.Bound:
		return 1
	}
	return 2
}

func slack(v, tol float64) float64 {
	if math.IsInf(v, 0) {
		return 0
	}
	return tol * math.Max(1, math.Abs(v))
}

func near(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

func inside(v, lo, hi, tol float64) bool {
	return v >= lo-slack(lo, tol) && v <= hi+slack(hi, tol)
}
