package ctmc

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lawRathod/queuesim/spec"
)

const fcfsDifferentMeansOpen = `{
  "name": "fcfs-different-means-open", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.25}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.125}}
  ],
  "stations": [{"name": "q", "servers": 1, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 2}
  }}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`

func TestFCFSDifferentMeansOpen(t *testing.T) {
	r := mustResolve(t, fcfsDifferentMeansOpen, nil)
	start := time.Now()
	res, states, err := (Backend{}).solve(r, spec.Options{Truncation: 16})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	wantRelative(t, find(t, res, "q", "", spec.Utilization), 0.5, 1e-3)
	wantRelative(t, find(t, res, "q", "a", spec.QueueLen), 0.625, 1e-3)
	wantRelative(t, find(t, res, "q", "b", spec.QueueLen), 0.4375, 1e-3)
	wantRelative(t, find(t, res, "q", "a", spec.ResponseTime), 2.5, 1e-3)
	wantRelative(t, find(t, res, "q", "b", spec.ResponseTime), 3.5, 1e-3)
	mass := truncationMass(t, res)
	t.Logf("open different means: states=%d time=%v truncation mass=%.3g", states, elapsed, mass)
}

const fcfsClosedDifferentMeans = `{
  "name": "fcfs-closed-different-means", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "z"},
    {"name": "b", "population": 1, "ref_station": "z"}
  ],
  "stations": [
    {"name": "z",  "servers": 0, "service": {"a": {"dist": "exp", "mean": 1},   "b": {"dist": "exp", "mean": 2}}},
    {"name": "s1", "servers": 1, "service": {"a": {"dist": "exp", "mean": 0.3}, "b": {"dist": "exp", "mean": 0.6}}},
    {"name": "s2", "servers": 1, "service": {"a": {"dist": "exp", "mean": 0.5}, "b": {"dist": "exp", "mean": 0.2}}}
  ],
  "routing": {
    "a": {"z": {"s1": 1}, "s1": {"s2": 1}, "s2": {"z": 1}},
    "b": {"z": {"s1": 1}, "s1": {"s2": 1}, "s2": {"z": 1}}
  }
}`

func TestFCFSClosedDifferentMeans(t *testing.T) {
	r := mustResolve(t, fcfsClosedDifferentMeans, nil)
	start := time.Now()
	res, states, err := (Backend{}).solve(r, spec.Options{})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if states != 26 {
		t.Errorf("state count = %d, want 26", states)
	}
	wantValue(t, find(t, res, "", "a", spec.Throughput), 0.9288449253, 1e-9)
	wantValue(t, find(t, res, "", "b", spec.Throughput), 0.3168882462, 1e-9)
	wantValue(t, find(t, res, "s1", "a", spec.QueueLen), 0.4497329655, 1e-9)
	wantValue(t, find(t, res, "s1", "b", spec.QueueLen), 0.2266516331, 1e-9)
	wantValue(t, find(t, res, "s2", "a", spec.QueueLen), 0.6214221092, 1e-9)
	wantValue(t, find(t, res, "s2", "b", spec.QueueLen), 0.1395718744, 1e-9)
	wantValue(t, find(t, res, "s1", "a", spec.ResponseTime), 0.4841851995, 1e-9)
	wantValue(t, find(t, res, "s1", "b", spec.ResponseTime), 0.7152415270, 1e-9)
	wantValue(t, find(t, res, "s2", "a", spec.ResponseTime), 0.6690267581, 1e-9)
	wantValue(t, find(t, res, "s2", "b", spec.ResponseTime), 0.4404450971, 1e-9)
	wantValue(t, find(t, res, "", "a", spec.ResponseTime), 1.1532119576, 1e-9)
	wantValue(t, find(t, res, "", "b", spec.ResponseTime), 1.1556866241, 1e-9)
	wantValue(t, find(t, res, "s1", "", spec.Utilization), 0.4687864253, 1e-9)
	wantValue(t, find(t, res, "s2", "", spec.Utilization), 0.5278001119, 1e-9)
	t.Logf("closed different means: states=%d time=%v", states, elapsed)
}

const fcfsClosedEqualMeans = `{
  "name": "fcfs-closed-equal-means", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "z"},
    {"name": "b", "population": 1, "ref_station": "z"}
  ],
  "stations": [
    {"name": "z",  "servers": 0, "service": {"a": {"dist": "exp", "mean": 1}, "b": {"dist": "exp", "mean": 2}}},
    {"name": "s1", "servers": 1, "service": {"a": {"dist": "exp", "mean": 0.3}, "b": {"dist": "exp", "mean": 0.3}}},
    {"name": "s2", "servers": 1, "service": {"a": {"dist": "exp", "mean": 0.5}, "b": {"dist": "exp", "mean": 0.5}}}
  ],
  "routing": {
    "a": {"z": {"s1": 1}, "s1": {"s2": 1}, "s2": {"z": 1}},
    "b": {"z": {"s1": 1}, "s1": {"s2": 1}, "s2": {"z": 1}}
  }
}`

func TestFCFSEqualMeansForcedOrder(t *testing.T) {
	r := mustResolve(t, fcfsClosedEqualMeans, nil)
	start := time.Now()
	res, states, err := (Backend{}).solveWith(r, spec.Options{}, true)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	compareWithMVA(t, r, res)
	wantValue(t, find(t, res, "", "a", spec.Throughput), 0.9314404432, 1e-9)
	wantValue(t, find(t, res, "", "b", spec.Throughput), 0.3099030471, 1e-9)
	t.Logf("equal means forced order: states=%d time=%v", states, elapsed)
}

const fcfsTwoServerClosed = `{
  "name": "fcfs-two-server-closed", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "q"},
    {"name": "b", "population": 2, "ref_station": "q"}
  ],
  "stations": [{"name": "q", "servers": 2, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }}],
  "routing": {"a": {"q": {"q": 1}}, "b": {"q": {"q": 1}}}
}`

func TestFCFSTwoServersOrderVsCount(t *testing.T) {
	r := mustResolve(t, fcfsTwoServerClosed, nil)
	start := time.Now()
	countRes, countStates, err := (Backend{}).solve(r, spec.Options{})
	countTime := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	orderRes, orderStates, err := (Backend{}).solveWith(r, spec.Options{}, true)
	orderTime := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	compareMeasures(t, orderRes, countRes)
	t.Logf("two servers: count states=%d time=%v, order states=%d time=%v",
		countStates, countTime, orderStates, orderTime)
}

func TestFCFSErlangMixed(t *testing.T) {
	// Choose a mixture with E[S] = 1 and E[S²] = 2, so the prompt's
	// λE[S²]/(2(1−ρ)) is the total M/G/1 queue length
	// ρ + λ²E[S²]/(2(1−ρ)).
	const (
		lambdaA = 0.2
		meanA   = 0.5
	)
	lambdaB := 0.2 * math.Sqrt(3) / 2
	meanB := 1 + 1/math.Sqrt(3)
	src := fmt.Sprintf(`{
  "name": "fcfs-erlang-mixed", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": %.17g}},
    {"name": "b", "arrival": {"dist": "exp", "rate": %.17g}}
  ],
  "stations": [{"name": "q", "servers": 1, "service": {
    "a": {"dist": "exp", "mean": %.17g},
    "b": {"dist": "erlang", "k": 2, "mean": %.17g}
  }}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`, lambdaA, lambdaB, meanA, meanB)
	r := mustResolve(t, src, nil)
	start := time.Now()
	res, states, err := (Backend{}).solve(r, spec.Options{Truncation: 12})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	lambda := lambdaA + lambdaB
	rho := lambdaA*meanA + lambdaB*meanB
	second := (lambdaA*2*meanA*meanA + lambdaB*1.5*meanB*meanB) / lambda
	if math.Abs(rho-lambda) > 1e-12 || math.Abs(second-2) > 1e-12 {
		t.Fatalf("mixture normalization: rho=%g lambda=%g E[S²]=%g", rho, lambda, second)
	}
	want := lambda * second / (2 * (1 - rho))
	total := find(t, res, "q", "a", spec.QueueLen).Value + find(t, res, "q", "b", spec.QueueLen).Value
	wantRelative(t, spec.Measure{Name: "total queue length", Value: total, Lo: total, Hi: total}, want, 1e-4)
	mass := truncationMass(t, res)
	if mass >= 1e-4 {
		t.Errorf("truncation mass = %g, want < 1e-4", mass)
	}
	t.Logf("erlang mixed: states=%d time=%v total=%.12g want=%.12g mass=%.3g", states, elapsed, total, want, mass)
}

func TestQueueOrderMaxStates(t *testing.T) {
	r := mustResolve(t, fcfsDifferentMeansOpen, nil)
	for _, maxStates := range []int{10, 1000} {
		_, _, err := (Backend{}).solve(r, spec.Options{Truncation: 16, MaxStates: maxStates})
		if err == nil {
			t.Fatalf("MaxStates=%d accepted an ordered FCFS chain", maxStates)
		}
		for _, want := range []string{"MaxStates", "queue order", "exponentially"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("MaxStates=%d error %q does not contain %q", maxStates, err, want)
			}
		}
	}
}

func wantRelative(t *testing.T, m spec.Measure, want, rel float64) {
	t.Helper()
	if math.Abs(m.Value-want) > rel*math.Abs(want) {
		t.Errorf("%s %s/%s = %.12g, want %.12g (rel %g)", m.Name, m.Station, m.Class, m.Value, want, rel)
	}
	if m.Lo != m.Value || m.Hi != m.Value {
		t.Errorf("%s %s/%s: exact measure has Value %v, Lo %v, Hi %v", m.Name, m.Station, m.Class, m.Value, m.Lo, m.Hi)
	}
}
