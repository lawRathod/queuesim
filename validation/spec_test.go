package validation

import (
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/analytic"
	"github.com/lawRathod/queuesim/spec"
	"github.com/lawRathod/queuesim/spec/simulate"
)

// The simulator cross-checks use one fixed seed and a fixed horizon per case.
// Each assertion names the exact value and asks whether the simulated 95%
// confidence interval contains it; there is no seed search.
const specSeed = int64(2026)

func resolveSpec(t *testing.T, src string) *spec.Resolved {
	t.Helper()
	s, err := spec.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	r, err := spec.Resolve(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func simulateSpec(t *testing.T, src string, opt spec.Options) *spec.Result {
	t.Helper()
	r := resolveSpec(t, src)
	opt.Seed = specSeed
	b := simulate.Backend{}
	if refs := b.Check(r); len(refs) > 0 {
		t.Fatalf("simulate refuses %q: %+v", r.Name, refs)
	}
	res, err := b.Solve(r, opt)
	if err != nil {
		t.Fatalf("simulate %q: %v", r.Name, err)
	}
	return res
}

func specMeasure(t *testing.T, res *spec.Result, station, class, name string) spec.Measure {
	t.Helper()
	for _, m := range res.Measures {
		if m.Station == station && m.Class == class && m.Name == name {
			return m
		}
	}
	t.Fatalf("no %s measure for station %q class %q", name, station, class)
	return spec.Measure{}
}

// assertInCI is assertTheory for a spec backend result: the exact value must
// lie inside the reported confidence interval.
func assertInCI(t *testing.T, res *spec.Result, station, class, name string, want float64) {
	t.Helper()
	m := specMeasure(t, res, station, class, name)
	verdict := "inside CI"
	if want < m.Lo || want > m.Hi {
		verdict = "OUTSIDE CI"
	}
	t.Logf("%-14s %-7s %-18s simulation %12.6g CI [%12.6g, %12.6g] exact %12.6g %s",
		station, class, name, m.Value, m.Lo, m.Hi, want, verdict)
	if verdict == "OUTSIDE CI" {
		t.Errorf("%s %s/%s: exact %.12g outside simulated CI [%.12g, %.12g]",
			name, station, class, want, m.Lo, m.Hi)
	}
}

// webTierSpec is the open feedback network from analytic/analytic_test.go:
// lb -> app -> db -> app, with 30% of app completions leaving the network.
const webTierSpec = `{
  "name": "web-tier", "time_unit": "ms",
  "parameters": {"rate": 0.008, "app_servers": 4, "db_ms": 20, "db_share": 0.7},
  "classes": [{"name": "req", "arrival": {"dist": "exp", "rate": "$rate"}}],
  "stations": [
    {"name": "lb",  "servers": 1, "service": {"req": {"dist": "exp", "mean": 10}}},
    {"name": "app", "servers": "$app_servers", "service": {"req": {"dist": "exp", "mean": 30}}},
    {"name": "db",  "servers": 1, "service": {"req": {"dist": "exp", "mean": "$db_ms"}}}
  ],
  "routing": {"req": {
    "source": {"lb": 1}, "lb": {"app": 1},
    "app": {"db": "$db_share", "sink": 0.3}, "db": {"app": 1}
  }}
}`

func TestSpecSimulateWebTier(t *testing.T) {
	t.Parallel()
	res := simulateSpec(t, webTierSpec, spec.Options{
		Replications: 30, Horizon: 1_000_000, Warmup: 100_000,
	})
	assertInCI(t, res, "", "req", spec.ResponseTime, 185.637)
	assertInCI(t, res, "lb", "", spec.Utilization, 0.08)
	assertInCI(t, res, "app", "", spec.Utilization, 0.2)
	assertInCI(t, res, "db", "", spec.Utilization, 0.37333)
}

// mm1Spec is one open class at rho = 0.8 with mean service 100 ms.
const mm1Spec = `{
  "name": "mm1", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.008}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 100}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestSpecSimulateMM1(t *testing.T) {
	t.Parallel()
	res := simulateSpec(t, mm1Spec, spec.Options{
		Replications: 30, Horizon: 1_000_000, Warmup: 100_000,
	})
	assertInCI(t, res, "q", "job", spec.QueueLen, 4)
	assertInCI(t, res, "", "job", spec.ResponseTime, 500)
}

// centralSpec is the closed central-server model with all-exponential service,
// so FCFS is a valid simulator discipline. Visits are term 1, cpu 10, disk1 6,
// disk2 3; demands are cpu 0.2 s, disk1 0.18 s, disk2 0.15 s, think time 5 s.
const centralSpec = `{
  "name": "central", "time_unit": "s",
  "parameters": {"users": 20},
  "classes": [{"name": "user", "population": "$users", "ref_station": "term"}],
  "stations": [
    {"name": "term",  "servers": 0, "service": {"user": {"dist": "exp", "mean": 5}}},
    {"name": "cpu",   "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.02}}},
    {"name": "disk1", "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.03}}},
    {"name": "disk2", "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.05}}}
  ],
  "routing": {"user": {
    "term": {"cpu": 1},
    "cpu": {"disk1": 0.6, "disk2": 0.3, "term": 0.1},
    "disk1": {"cpu": 1}, "disk2": {"cpu": 1}
  }}
}`

func TestSpecSimulateCentralServer(t *testing.T) {
	t.Parallel()
	res := simulateSpec(t, centralSpec, spec.Options{
		Replications: 30, Horizon: 1000, Warmup: 100,
	})
	assertInCI(t, res, "", "user", spec.Throughput, 3.2542490357)
	assertInCI(t, res, "", "user", spec.ResponseTime, 1.1458111475)
	assertInCI(t, res, "cpu", "user", spec.QueueLen, 1.5795249290)
}

// mm1kSpec is M/M/1/K with lambda = 0.008/ms, mean service 100 ms and
// capacity 5. QueueLen is waiting plus in service, so it is L = 1.8683320323.
const mm1kSpec = `{
  "name": "mm1k", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.008}}],
  "stations": [{"name": "q", "servers": 1, "capacity": 5,
    "service": {"job": {"dist": "exp", "mean": 100}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestSpecSimulateMM1K(t *testing.T) {
	t.Parallel()
	res := simulateSpec(t, mm1kSpec, spec.Options{
		Replications: 30, Horizon: 1_000_000, Warmup: 100_000,
	})
	assertInCI(t, res, "q", "", spec.Blocking, 0.0888194987)
	assertInCI(t, res, "q", "job", spec.QueueLen, 1.8683320323)
}

// repairSpec is the 10-machine, 2-repairer closed repair model. The life
// station is a delay station, so network throughput is the failure rate
// (10 - 1.0386378186) / 1000 = 0.0089613622 per ms.
const repairSpec = `{
  "name": "machine-repair", "time_unit": "ms",
  "classes": [{"name": "machine", "population": 10, "ref_station": "life"}],
  "stations": [
    {"name": "life", "servers": 0, "service": {"machine": {"dist": "exp", "mean": 1000}}},
    {"name": "fix",  "servers": 2, "service": {"machine": {"dist": "exp", "mean": 100}}}
  ],
  "routing": {"machine": {"life": {"fix": 1}, "fix": {"life": 1}}}
}`

func TestSpecSimulateMachineRepair(t *testing.T) {
	t.Parallel()
	res := simulateSpec(t, repairSpec, spec.Options{
		Replications: 40, Horizon: 400_000, Warmup: 100_000,
	})
	assertInCI(t, res, "", "machine", spec.Throughput, 0.0089613622)
	assertInCI(t, res, "fix", "machine", spec.QueueLen, 1.0386378186)
}

// twoClosedSpec is a product-form two-class closed network with equal
// exponential means per station, which both MVA and FCFS simulation solve.
// The requested asymmetric demands cannot be FCFS product-form, so this case
// compares the simulator with analytic.MVA on a spec both accept.
const twoClosedSpec = `{
  "name": "two-class-closed", "time_unit": "s",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "s1"},
    {"name": "b", "population": 3, "ref_station": "s1"}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 0.1},
      "b": {"dist": "exp", "mean": 0.1}
    }},
    {"name": "s2", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 0.2},
      "b": {"dist": "exp", "mean": 0.2}
    }}
  ],
  "routing": {
    "a": {"s1": {"s2": 1}, "s2": {"s1": 1}},
    "b": {"s1": {"s2": 1}, "s2": {"s1": 1}}
  }
}`

func TestSpecSimulateTwoClosedClasses(t *testing.T) {
	t.Parallel()
	r := resolveSpec(t, twoClosedSpec)
	mva := analytic.MVA{}
	if refs := mva.Check(r); len(refs) > 0 {
		t.Fatalf("mva refuses the comparison spec: %+v", refs)
	}
	exact, err := mva.Solve(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	res := simulateSpec(t, twoClosedSpec, spec.Options{
		Replications: 30, Horizon: 200, Warmup: 20,
	})
	for _, m := range exact.Measures {
		if m.Name == spec.Utilization {
			assertInCI(t, res, m.Station, "", spec.Utilization, m.Value)
		}
	}
	for _, c := range []string{"a", "b"} {
		assertInCI(t, res, "", c, spec.Throughput, specMeasure(t, exact, "", c, spec.Throughput).Value)
		assertInCI(t, res, "", c, spec.ResponseTime, specMeasure(t, exact, "", c, spec.ResponseTime).Value)
	}
	for _, station := range []string{"s1", "s2"} {
		for _, c := range []string{"a", "b"} {
			assertInCI(t, res, station, c, spec.QueueLen, specMeasure(t, exact, station, c, spec.QueueLen).Value)
			assertInCI(t, res, station, c, spec.ResponseTime, specMeasure(t, exact, station, c, spec.ResponseTime).Value)
		}
	}
}

// mg1UniformSpec is an M/G/1 queue with Poisson arrivals at 0.008/ms and
// uniform service on [50, 150] ms. Pollaczek-Khinchine gives the mean number
// waiting plus in service: L = rho + lambda^2 E[S^2] / (2(1-rho)).
const mg1UniformSpec = `{
  "name": "mg1-uniform", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.008}}],
  "stations": [{"name": "q", "servers": 1,
    "service": {"job": {"dist": "uniform", "min": 50, "max": 150}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestSpecSimulateMG1Uniform(t *testing.T) {
	t.Parallel()
	const (
		lambda = 0.008
		meanS  = 100.0
		varS   = (150.0 - 50.0) * (150.0 - 50.0) / 12
	)
	es2 := varS + meanS*meanS
	rho := lambda * meanS
	want := rho + lambda*lambda*es2/(2*(1-rho))
	res := simulateSpec(t, mg1UniformSpec, spec.Options{
		Replications: 30, Horizon: 400_000, Warmup: 40_000,
	})
	assertInCI(t, res, "q", "job", spec.QueueLen, want)
	if math.Abs(want-2.5333333333) > 1e-9 {
		t.Fatalf("test's P-K value = %.12g, want 2.5333333333", want)
	}
}
