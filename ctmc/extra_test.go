package ctmc

import (
	"testing"

	"github.com/lawRathod/queuesim/analytic"
	"github.com/lawRathod/queuesim/spec"
)

// A two-class FCFS station with one exponential mean is exactly the M/M/1
// multiclass case Jackson and MVA handle. It exercises the active/queued split
// the CTMC keeps for FCFS.
const multiclassFCFSOpen = `{
  "name": "mcfcfs-open", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.2}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.3}}
  ],
  "stations": [{"name": "q", "servers": 1, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`

func TestMulticlassFCFSOpen(t *testing.T) {
	r := mustResolve(t, multiclassFCFSOpen, nil)
	got := mustSolve(t, r, spec.Options{Truncation: 60})
	jackson := analytic.Jackson{}
	if refs := jackson.Check(r); len(refs) > 0 {
		t.Fatalf("jackson refuses the comparison spec: %+v", refs)
	}
	want, err := jackson.Solve(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	compareMeasures(t, got, want)
}

const multiclassFCFSTwoServers = `{
  "name": "mcfcfs-open2", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.2}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.3}}
  ],
  "stations": [{"name": "q", "servers": 2, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`

func TestMulticlassFCFSTwoServers(t *testing.T) {
	r := mustResolve(t, multiclassFCFSTwoServers, nil)
	got := mustSolve(t, r, spec.Options{Truncation: 60})
	jackson := analytic.Jackson{}
	if refs := jackson.Check(r); len(refs) > 0 {
		t.Fatalf("jackson refuses the comparison spec: %+v", refs)
	}
	want, err := jackson.Solve(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	compareMeasures(t, got, want)
}

const multiclassFCFSClosed = `{
  "name": "mcfcfs-closed", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "s1"},
    {"name": "b", "population": 2, "ref_station": "s1"}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 1},
      "b": {"dist": "exp", "mean": 1}
    }},
    {"name": "s2", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 1}
    }}
  ],
  "routing": {
    "a": {"s1": {"s2": 1}, "s2": {"s1": 1}},
    "b": {"s1": {"s1": 1}}
  }
}`

func TestMulticlassFCFSClosed(t *testing.T) {
	r := mustResolve(t, multiclassFCFSClosed, nil)
	got := mustSolve(t, r, spec.Options{})
	compareWithMVA(t, r, got)
}

const me2ps = `{
  "name": "me2-ps", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
  "stations": [{"name": "q", "servers": 1, "discipline": "ps", "service": {"job": {"dist": "erlang", "k": 2, "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestPSPhases(t *testing.T) {
	// M/G/1-PS has L = ρ/(1-ρ) regardless of the service distribution.
	r := mustResolve(t, me2ps, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 100})
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 1.0, 1e-6)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 2.0, 1e-6)
}

const centralDelayErlang = `{
  "name": "central-erlang-delay", "time_unit": "s",
  "parameters": {"users": 5},
  "classes": [{"name": "user", "population": "$users", "ref_station": "term"}],
  "stations": [
    {"name": "term",  "servers": 0, "service": {"user": {"dist": "erlang", "k": 2, "mean": 5}}},
    {"name": "cpu",   "servers": 1, "discipline": "ps", "service": {"user": {"dist": "exp", "mean": 0.02}}},
    {"name": "disk1", "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.03}}},
    {"name": "disk2", "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.05}}}
  ],
  "routing": {"user": {
    "term": {"cpu": 1},
    "cpu": {"disk1": 0.6, "disk2": 0.3, "term": 0.1},
    "disk1": {"cpu": 1}, "disk2": {"cpu": 1}
  }}
}`

func TestDelayPhases(t *testing.T) {
	r := mustResolve(t, centralDelayErlang, nil)
	got := mustSolve(t, r, spec.Options{})
	compareWithMVA(t, r, got)
}

const routedLoss = `{
  "name": "routed-loss", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
  "stations": [
    {"name": "q1", "servers": 1, "service": {"job": {"dist": "exp", "mean": 1}}},
    {"name": "q2", "servers": 1, "capacity": 1, "service": {"job": {"dist": "exp", "mean": 1}}}
  ],
  "routing": {"job": {"source": {"q1": 1}, "q1": {"q2": 1}, "q2": {"sink": 1}}}
}`

func TestRoutedBlocking(t *testing.T) {
	// q1 is effectively an M/M/1 at λ = 0.5, so its departures are Poisson at
	// 0.5. q2 is then an M/M/1/1 loss system: B = a/(1+a) = 1/3, L = a(1-B),
	// and X = 1/3. The truncation at q1 is far above its queue.
	r := mustResolve(t, routedLoss, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 40})
	wantValue(t, find(t, res, "q2", "", spec.Blocking), 1.0/3, 1e-6)
	wantValue(t, find(t, res, "q2", "job", spec.QueueLen), 1.0/3, 1e-6)
	wantValue(t, find(t, res, "q2", "job", spec.Throughput), 1.0/3, 1e-6)
	wantValue(t, find(t, res, "q1", "job", spec.Throughput), 0.5, 1e-6)
	wantValue(t, find(t, res, "", "job", spec.Throughput), 1.0/3, 1e-6)
}

const priorityDifferentMeans = `{
  "name": "priority-means", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.2}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.3}}
  ],
  "stations": [{"name": "q", "servers": 1, "discipline": "priority", "service": {
    "a": {"dist": "exp", "mean": 0.5},
    "b": {"dist": "exp", "mean": 2}
  }, "priority": {"a": 0, "b": 1}}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`

func TestPriorityDifferentMeans(t *testing.T) {
	// Preemptive priority M/M/1: class a is an M/M/1 at ρ_a = 0.1. Class b's
	// mean response is (1/μ_b)/[(1-ρ_a-ρ_b)(1-ρ_a)] times the extra
	// high-priority busy-period factor 1 + ρ_a μ_b / (μ_a (1-ρ_a)).
	const (
		lambdaA, muA = 0.2, 2.0
		lambdaB, muB = 0.3, 0.5
	)
	rhoA := lambdaA / muA
	rhoB := lambdaB / muB
	wantA := rhoA / (1 - rhoA)
	wantRB := (1 / muB) / (1 - rhoA - rhoB) * (1 + rhoA*muB/(muA*(1-rhoA)))
	wantB := lambdaB * wantRB

	r := mustResolve(t, priorityDifferentMeans, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 100})
	wantValue(t, find(t, res, "q", "a", spec.QueueLen), wantA, 1e-6)
	wantValue(t, find(t, res, "q", "b", spec.QueueLen), wantB, 1e-6)
	wantValue(t, find(t, res, "q", "a", spec.ResponseTime), wantA/lambdaA, 1e-6)
	wantValue(t, find(t, res, "q", "b", spec.ResponseTime), wantRB, 1e-6)
	wantValue(t, find(t, res, "q", "", spec.Utilization), rhoA+rhoB, 1e-6)
}
