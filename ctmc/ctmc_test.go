package ctmc

import (
	"math"
	"testing"
)

// birthDeath builds an M/M/1/K birth-death chain: births at rate lambda from
// every state below K, deaths at rate mu from every state above 0.
func birthDeath(k int, lambda, mu float64) *Generator {
	g := New(k + 1)
	g.Add(0, 1, lambda)
	for i := 1; i < k; i++ {
		g.Add(i, i+1, lambda)
		g.Add(i, i-1, mu)
	}
	g.Add(k, k-1, mu)
	return g
}

func TestStationaryBirthDeath(t *testing.T) {
	const (
		k      = 12
		lambda = 0.8
		mu     = 1.0
	)
	g := birthDeath(k, lambda, mu)
	sol, err := g.Stationary()
	if err != nil {
		t.Fatal(err)
	}
	if sol.Method != "gauss-seidel" {
		t.Errorf("Method = %q, want gauss-seidel", sol.Method)
	}
	if sol.Residual > 1e-11 {
		t.Errorf("Residual = %g, want <= 1e-11", sol.Residual)
	}
	rho := lambda / mu
	norm := (1 - math.Pow(rho, float64(k+1))) / (1 - rho)
	var sum float64
	for i, got := range sol.Prob {
		want := math.Pow(rho, float64(i)) / norm
		if math.Abs(got-want) > 1e-10 {
			t.Errorf("pi[%d] = %.15g, want %.15g", i, got, want)
		}
		sum += got
	}
	if math.Abs(sum-1) > 1e-12 {
		t.Errorf("sum(pi) = %.15g, want 1", sum)
	}

	// The power fallback must land on the same distribution.
	power, err := g.stationary(0)
	if err != nil {
		t.Fatal(err)
	}
	if power.Method != "power" {
		t.Errorf("fallback Method = %q, want power", power.Method)
	}
	if power.Residual > 1e-11 {
		t.Errorf("fallback Residual = %g, want <= 1e-11", power.Residual)
	}
	for i := range sol.Prob {
		if math.Abs(power.Prob[i]-sol.Prob[i]) > 1e-11 {
			t.Errorf("power pi[%d] = %.15g, gauss-seidel %.15g", i, power.Prob[i], sol.Prob[i])
		}
	}
}

// twoState builds a two-state chain with 0 -> 1 at rate lambda and 1 -> 0 at
// rate mu.
func twoState(lambda, mu float64) *Generator {
	g := New(2)
	g.Add(0, 1, lambda)
	g.Add(1, 0, mu)
	return g
}

func TestTransientTwoState(t *testing.T) {
	const (
		lambda = 0.3
		mu     = 0.2
		tm     = 1.5
	)
	g := twoState(lambda, mu)
	got, err := g.Transient(tm, []float64{1, 0})
	if err != nil {
		t.Fatal(err)
	}
	if got.ErrorBound > 1e-12 {
		t.Errorf("ErrorBound = %g, want <= 1e-12", got.ErrorBound)
	}
	decay := math.Exp(-(lambda + mu) * tm)
	want0 := mu/(lambda+mu) + lambda/(lambda+mu)*decay
	want1 := 1 - want0
	if math.Abs(got.Prob[0]-want0) > 1e-12 {
		t.Errorf("p0(%.2f) = %.15g, want %.15g", tm, got.Prob[0], want0)
	}
	if math.Abs(got.Prob[1]-want1) > 1e-12 {
		t.Errorf("p1(%.2f) = %.15g, want %.15g", tm, got.Prob[1], want1)
	}
	var sum float64
	for _, p := range got.Prob {
		sum += p
	}
	if math.Abs(sum+got.ErrorBound-1) > 1e-12 {
		t.Errorf("mass + bound = %.15g, want 1", sum+got.ErrorBound)
	}

	// A long time should approach the stationary distribution.
	long, err := g.Transient(200, []float64{1, 0})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(long.Prob[0]-mu/(lambda+mu)) > 1e-9 {
		t.Errorf("p0(200) = %.15g, want %.15g", long.Prob[0], mu/(lambda+mu))
	}
}

func TestExpectedReward(t *testing.T) {
	got, err := ExpectedReward([]float64{0.25, 0.75}, []float64{8, 2})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-3.5) > 1e-15 {
		t.Errorf("ExpectedReward = %v, want 3.5", got)
	}
	if _, err := ExpectedReward([]float64{1}, []float64{1, 2}); err == nil {
		t.Error("ExpectedReward accepted vectors of different lengths")
	}
}

func TestStationaryAbsorbingFallback(t *testing.T) {
	// State 1 is absorbing. Gauss-Seidel refuses a row with no outflow, so
	// the public solver must take the uniformized power path.
	g := New(2)
	g.Add(0, 1, 1)
	sol, err := g.Stationary()
	if err != nil {
		t.Fatal(err)
	}
	if sol.Method != "power" {
		t.Errorf("Method = %q, want power", sol.Method)
	}
	if math.Abs(sol.Prob[0]) > 1e-12 || math.Abs(sol.Prob[1]-1) > 1e-12 {
		t.Errorf("stationary distribution = %v, want [0 1]", sol.Prob)
	}
	if sol.Residual > 1e-12 {
		t.Errorf("Residual = %g, want <= 1e-12", sol.Residual)
	}
}

func TestTransientBirthDeathMass(t *testing.T) {
	g := birthDeath(8, 0.7, 1.0)
	got, err := g.Transient(3.5, []float64{1, 0, 0, 0, 0, 0, 0, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	if got.ErrorBound > 1e-12 {
		t.Errorf("ErrorBound = %g, want <= 1e-12", got.ErrorBound)
	}
	var sum float64
	for _, p := range got.Prob {
		if p < 0 {
			t.Errorf("negative probability %g", p)
		}
		sum += p
	}
	if math.Abs(sum+got.ErrorBound-1) > 1e-12 {
		t.Errorf("mass + bound = %.15g, want 1", sum+got.ErrorBound)
	}
	// The chain has no absorbing state, so the mass must be conserved.
	before := 1.0
	_ = before
}
