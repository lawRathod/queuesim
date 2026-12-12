// Package ctmc solves continuous-time Markov chains exactly. It provides a
// sparse generator, stationary and transient distributions, expected rewards,
// and a spec backend that builds a chain from a declarative queueing network.
//
// A Generator is built from states and transition rates. The caller chooses
// the state indexes; the generator derives each state's diagonal from the
// outgoing rates. States with no outgoing transitions are allowed; a chain
// with more than one closed communicating class has no unique stationary
// distribution.
package ctmc

import (
	"fmt"
	"math"
	"sort"
)

// Generator is a sparse infinitesimal generator for a finite CTMC. Add
// off-diagonal transition rates with Add; the diagonal of each row is the
// negative sum of that row's rates.
type Generator struct {
	n     int
	rows  [][]transition
	cols  [][]transition
	rates []float64 // total outgoing rate of each state
	built bool
}

type transition struct {
	state int
	rate  float64
}

// New returns an empty generator with n states.
func New(n int) *Generator {
	if n < 0 {
		panic("ctmc: negative state count")
	}
	return &Generator{n: n, rows: make([][]transition, n)}
}

// Add records a transition from state from to state to at the given rate.
// Rates must be non-negative and finite; the diagonal is derived, so from and
// to must differ. Adding the same pair more than once sums the rates.
func (g *Generator) Add(from, to int, rate float64) {
	if from < 0 || from >= g.n || to < 0 || to >= g.n {
		panic(fmt.Sprintf("ctmc: transition %d -> %d is outside %d states", from, to, g.n))
	}
	if from == to {
		panic(fmt.Sprintf("ctmc: self transition at state %d", from))
	}
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		panic(fmt.Sprintf("ctmc: transition %d -> %d has invalid rate %v", from, to, rate))
	}
	if rate == 0 {
		return
	}
	g.rows[from] = append(g.rows[from], transition{state: to, rate: rate})
	g.built = false
}

// States returns the number of states in the generator.
func (g *Generator) States() int { return g.n }

// Solution is a stationary distribution and the work it took to find it.
// Method is "gauss-seidel" or "power"; Iterations counts sweeps or power
// steps, and Residual is max_j |(π Q)_j|.
type Solution struct {
	Prob       []float64
	Iterations int
	Residual   float64
	Method     string
}

// TransientSolution is a transient distribution at a time t. Prob sums to
// 1 - ErrorBound, the mass discarded by truncating the uniformization series.
// Iterations is the number of Poisson terms used.
type TransientSolution struct {
	Prob       []float64
	Iterations int
	ErrorBound float64
}

const (
	stationaryTolerance = 1e-13
	gaussSeidelSweeps   = 100_000
	powerSweeps         = 2_000_000
	// maxPoissonTerms caps the uniformization series. A chain whose rate
	// times t needs more terms is outside this solver's practical range.
	maxPoissonTerms = 20_000_000
)

// build aggregates duplicate transitions and derives the diagonal rates.
func (g *Generator) build() error {
	if g.built {
		return nil
	}
	if g.n == 0 {
		return fmt.Errorf("ctmc: generator has no states")
	}
	for i := range g.rows {
		sort.Slice(g.rows[i], func(a, b int) bool {
			return g.rows[i][a].state < g.rows[i][b].state
		})
		out := g.rows[i][:0]
		for _, e := range g.rows[i] {
			if len(out) > 0 && out[len(out)-1].state == e.state {
				out[len(out)-1].rate += e.rate
				continue
			}
			out = append(out, e)
		}
		g.rows[i] = out
	}
	g.rates = make([]float64, g.n)
	g.cols = make([][]transition, g.n)
	for i, row := range g.rows {
		var total float64
		for _, e := range row {
			if e.rate < 0 || math.IsNaN(e.rate) || math.IsInf(e.rate, 0) {
				return fmt.Errorf("ctmc: state %d transition to %d has invalid rate %v", i, e.state, e.rate)
			}
			total += e.rate
			g.cols[e.state] = append(g.cols[e.state], transition{state: i, rate: e.rate})
		}
		g.rates[i] = total
	}
	g.built = true
	return nil
}

// Stationary returns the stationary distribution. It applies Gauss-Seidel to
// πQ = 0 and falls back to the uniformized power method when the sweeps do not
// drive the residual below tolerance.
func (g *Generator) Stationary() (Solution, error) {
	return g.stationary(gaussSeidelSweeps)
}

// stationary is Stationary with an explicit Gauss-Seidel sweep budget, so a
// test can force the power fallback. A non-positive budget skips Gauss-Seidel.
func (g *Generator) stationary(gsSweeps int) (Solution, error) {
	if err := g.build(); err != nil {
		return Solution{}, err
	}
	if gsSweeps > 0 {
		if sol, ok := g.gaussSeidel(stationaryTolerance, gsSweeps); ok {
			return sol, nil
		}
	}
	return g.powerStationary(stationaryTolerance, powerSweeps)
}

// gaussSeidel solves πQ = 0 by updating each π_j in place from the latest
// values of the other states, then normalizing the vector after each sweep.
func (g *Generator) gaussSeidel(tol float64, maxSweeps int) (Solution, bool) {
	n := g.n
	pi := make([]float64, n)
	for i := range pi {
		pi[i] = 1 / float64(n)
	}
	res := make([]float64, n)
	for sweep := 1; sweep <= maxSweeps; sweep++ {
		for j := 0; j < n; j++ {
			if g.rates[j] == 0 {
				return Solution{}, false
			}
			var sum float64
			for _, e := range g.cols[j] {
				sum += pi[e.state] * e.rate
			}
			pi[j] = sum / g.rates[j]
		}
		var total float64
		ok := true
		for _, v := range pi {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				ok = false
				break
			}
			total += v
		}
		if !ok || total <= 0 {
			return Solution{}, false
		}
		for i := range pi {
			pi[i] /= total
		}
		r := g.residual(pi, res)
		if r <= tol {
			return Solution{Prob: pi, Iterations: sweep, Residual: r, Method: "gauss-seidel"}, true
		}
	}
	return Solution{}, false
}

// powerStationary applies π ← πA with A = I + Q/ν, where ν is the largest
// outgoing rate. A is row-stochastic, so the iteration preserves mass before
// the normalization that removes round-off.
func (g *Generator) powerStationary(tol float64, maxIter int) (Solution, error) {
	nu := 0.0
	for _, r := range g.rates {
		if r > nu {
			nu = r
		}
	}
	if nu == 0 {
		return Solution{}, fmt.Errorf("ctmc: every state is absorbing; no unique stationary distribution")
	}
	n := g.n
	pi := make([]float64, n)
	next := make([]float64, n)
	for i := range pi {
		pi[i] = 1 / float64(n)
	}
	res := make([]float64, n)
	for iter := 1; iter <= maxIter; iter++ {
		for i := range next {
			next[i] = 0
		}
		for i, p := range pi {
			if p == 0 {
				continue
			}
			next[i] += p * (1 - g.rates[i]/nu)
			for _, e := range g.rows[i] {
				next[e.state] += p * e.rate / nu
			}
		}
		var total float64
		for _, v := range next {
			total += v
		}
		if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
			return Solution{}, fmt.Errorf("ctmc: power iteration lost its probability mass at step %d", iter)
		}
		for i := range next {
			next[i] /= total
		}
		pi, next = next, pi
		r := g.residual(pi, res)
		if r <= tol {
			return Solution{Prob: pi, Iterations: iter, Residual: r, Method: "power"}, nil
		}
	}
	return Solution{}, fmt.Errorf("ctmc: power iteration did not converge in %d iterations (residual %g)", maxIter, g.residual(pi, res))
}

// residual fills res with πQ and returns max_j |(πQ)_j|.
func (g *Generator) residual(pi, res []float64) float64 {
	for i := range res {
		res[i] = 0
	}
	for i, p := range pi {
		if p == 0 {
			continue
		}
		res[i] -= p * g.rates[i]
		for _, e := range g.rows[i] {
			res[e.state] += p * e.rate
		}
	}
	var max float64
	for _, v := range res {
		if a := math.Abs(v); a > max {
			max = a
		}
	}
	return max
}

// Transient returns the distribution at time t starting from initial. It
// uniformizes Q with ν = max_i(-Q_ii): p(t) = e^{-νt} Σ_k (νt)^k/k! p(0) P^k,
// where P = I + Q/ν. The series stops once the bound on the discarded Poisson
// tail is below 1e-14; ErrorBound reports that bound, so Prob sums to
// 1 - ErrorBound.
func (g *Generator) Transient(t float64, initial []float64) (TransientSolution, error) {
	if err := g.build(); err != nil {
		return TransientSolution{}, err
	}
	if t < 0 || math.IsNaN(t) || math.IsInf(t, 0) {
		return TransientSolution{}, fmt.Errorf("ctmc: transient time %v must be finite and non-negative", t)
	}
	if len(initial) != g.n {
		return TransientSolution{}, fmt.Errorf("ctmc: initial vector has %d entries, want %d", len(initial), g.n)
	}
	cur := make([]float64, g.n)
	var total float64
	for i, v := range initial {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return TransientSolution{}, fmt.Errorf("ctmc: initial probability %d is invalid: %v", i, v)
		}
		cur[i] = v
		total += v
	}
	if total <= 0 {
		return TransientSolution{}, fmt.Errorf("ctmc: initial vector has no probability mass")
	}
	for i := range cur {
		cur[i] /= total
	}
	if t == 0 {
		return TransientSolution{Prob: cur, ErrorBound: 0}, nil
	}
	nu := 0.0
	for _, r := range g.rates {
		if r > nu {
			nu = r
		}
	}
	if nu == 0 {
		return TransientSolution{Prob: cur, ErrorBound: 0}, nil
	}
	weights, tail, err := poissonWeights(nu*t, 1e-14)
	if err != nil {
		return TransientSolution{}, err
	}
	result := make([]float64, g.n)
	next := make([]float64, g.n)
	for k, w := range weights {
		if w != 0 {
			for i, p := range cur {
				if p != 0 {
					result[i] += w * p
				}
			}
		}
		if k == len(weights)-1 {
			break
		}
		for i := range next {
			next[i] = 0
		}
		for i, p := range cur {
			if p == 0 {
				continue
			}
			next[i] += p * (1 - g.rates[i]/nu)
			for _, e := range g.rows[i] {
				next[e.state] += p * e.rate / nu
			}
		}
		cur, next = next, cur
	}
	return TransientSolution{Prob: result, Iterations: len(weights), ErrorBound: tail}, nil
}

// poissonWeights returns w_k = e^{-mean} mean^k/k! for k = 0..K, where K is
// far enough into the upper tail that the discarded tail bound is at most tol.
// It starts at the mode and recurses both ways, so it stays stable when
// e^{-mean} underflows.
func poissonWeights(mean, tol float64) ([]float64, float64, error) {
	if mean == 0 {
		return []float64{1}, 0, nil
	}
	if mean < 0 || math.IsNaN(mean) || math.IsInf(mean, 0) {
		return nil, 0, fmt.Errorf("ctmc: invalid uniformization parameter %v", mean)
	}
	if mean > float64(maxPoissonTerms) {
		return nil, 0, fmt.Errorf("ctmc: uniformization rate %v is too large for a stable Poisson series", mean)
	}
	mode := int(math.Floor(mean))
	logMode, _ := math.Lgamma(float64(mode + 1))
	wMode := math.Exp(-mean + float64(mode)*math.Log(mean) - logMode)
	if wMode == 0 {
		return nil, 0, fmt.Errorf("ctmc: uniformization rate %v is too large for a stable Poisson series", mean)
	}
	sigma := math.Sqrt(mean)
	K := mode + int(math.Ceil(16*sigma)) + 100
	if K > maxPoissonTerms {
		return nil, 0, fmt.Errorf("ctmc: uniformization needs %d Poisson terms, above the %d-term limit", K+1, maxPoissonTerms)
	}
	for {
		w := make([]float64, K+1)
		w[mode] = wMode
		for k := mode; k < K; k++ {
			w[k+1] = w[k] * mean / float64(k+1)
		}
		for k := mode; k > 0; k-- {
			w[k-1] = w[k] * float64(k) / mean
		}
		// Bound the discarded upper tail by the next term and the geometric
		// ratio after it. Using 1-Σw_k would stall at the floating-point floor
		// even when the true tail is far below the tolerance.
		tail := w[K] * mean / float64(K+1)
		if ratio := mean / float64(K+2); ratio < 1 {
			tail /= 1 - ratio
		}
		if tail <= tol {
			return w, tail, nil
		}
		if K >= maxPoissonTerms {
			return nil, 0, fmt.Errorf("ctmc: uniformization tail %g did not reach %g within %d terms", tail, tol, maxPoissonTerms)
		}
		K += K/5 + 20
		if K > maxPoissonTerms {
			K = maxPoissonTerms
		}
	}
}

// ExpectedReward returns Σ p_i r_i, the expected reward of r under p. The
// vectors must have the same length; p need not sum to one (for example after
// a truncated transient solve, the reward is scaled by the retained mass).
func ExpectedReward(prob, reward []float64) (float64, error) {
	if len(prob) != len(reward) {
		return 0, fmt.Errorf("ctmc: probability vector has %d entries, reward has %d", len(prob), len(reward))
	}
	var sum float64
	for i := range prob {
		if math.IsNaN(prob[i]) || math.IsInf(prob[i], 0) {
			return 0, fmt.Errorf("ctmc: probability %d is invalid: %v", i, prob[i])
		}
		if math.IsNaN(reward[i]) || math.IsInf(reward[i], 0) {
			return 0, fmt.Errorf("ctmc: reward %d is invalid: %v", i, reward[i])
		}
		sum += prob[i] * reward[i]
	}
	return sum, nil
}
