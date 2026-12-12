package simulate

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
)

func mustResolve(t *testing.T, src string, overrides map[string]float64) *spec.Resolved {
	t.Helper()
	s, err := spec.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	r, err := spec.Resolve(s, overrides)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func find(t *testing.T, res *spec.Result, station, class, name string) spec.Measure {
	t.Helper()
	for _, m := range res.Measures {
		if m.Station == station && m.Class == class && m.Name == name {
			return m
		}
	}
	t.Fatalf("no %s measure for station %q class %q", name, station, class)
	return spec.Measure{}
}

func contains(lo, hi, v float64) bool { return lo <= v && v <= hi }

const unitSeconds = `{
  "name": "unit-seconds", "time_unit": "s",
  "classes": [{"name": "job", "arrival": {"dist": "det", "mean": 1}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "det", "mean": 0.1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestCheckRefusesNonFCFS(t *testing.T) {
	for _, discipline := range []string{spec.PS, spec.LCFSPR, spec.Priority} {
		t.Run(discipline, func(t *testing.T) {
			priority := ""
			if discipline == spec.Priority {
				priority = `, "priority": {"a": 1}`
			}
			src := fmt.Sprintf(`{
  "name": "non-fcfs", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "discipline": %q%s,
    "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`, discipline, priority)
			r := mustResolve(t, src, nil)
			refs := (Backend{}).Check(r)
			if len(refs) != 1 {
				t.Fatalf("Check = %+v, want one refusal", refs)
			}
			if refs[0].Element != "station q" {
				t.Errorf("Element = %q, want station q", refs[0].Element)
			}
			if !strings.Contains(refs[0].Reason, discipline) {
				t.Errorf("Reason = %q, want it to name %q", refs[0].Reason, discipline)
			}
			if _, err := (Backend{}).Solve(r, spec.Options{}); err == nil || !strings.Contains(err.Error(), "station q") {
				t.Errorf("Solve error = %v, want it to name station q", err)
			}
		})
	}
}

func TestCheckRefusesMixedStochasticRouting(t *testing.T) {
	const src = `{
  "name": "mixed-routing", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.1}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.1}}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 1}, "b": {"dist": "exp", "mean": 1}}},
    {"name": "s2", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 1}, "b": {"dist": "exp", "mean": 1}}},
    {"name": "s3", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 1}, "b": {"dist": "exp", "mean": 1}}}
  ],
  "routing": {
    "a": {"source": {"s1": 1}, "s1": {"s2": 0.5, "s3": 0.5}, "s2": {"sink": 1}, "s3": {"sink": 1}},
    "b": {"source": {"s1": 1}, "s1": {"s2": 0.8, "s3": 0.2}, "s2": {"sink": 1}, "s3": {"sink": 1}}
  }
}`
	r := mustResolve(t, src, nil)
	refs := (Backend{}).Check(r)
	if len(refs) != 1 {
		t.Fatalf("Check = %+v, want one refusal", refs)
	}
	if refs[0].Element != "station s1" {
		t.Errorf("Element = %q, want station s1", refs[0].Element)
	}
	if !strings.Contains(refs[0].Reason, "routing") {
		t.Errorf("Reason = %q, want it to mention routing", refs[0].Reason)
	}
}

func TestCheckRefusesClosedCapacity(t *testing.T) {
	const src = `{
  "name": "closed-capacity", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "capacity": 1,
    "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`
	r := mustResolve(t, src, nil)
	refs := (Backend{}).Check(r)
	if len(refs) != 1 {
		t.Fatalf("Check = %+v, want one refusal", refs)
	}
	if refs[0].Element != "station q" {
		t.Errorf("Element = %q, want station q", refs[0].Element)
	}
	if !strings.Contains(refs[0].Reason, "closed") {
		t.Errorf("Reason = %q, want it to mention the closed class", refs[0].Reason)
	}
}

func TestMakeRunConfigDefaults(t *testing.T) {
	const mm1 = `{
  "name": "mm1", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.008}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 100}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`
	r := mustResolve(t, mm1, nil)
	cfg, err := makeRunConfig(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.replications != 30 || cfg.confidence != 0.95 {
		t.Errorf("defaults = %d reps at %v confidence, want 30 at 0.95", cfg.replications, cfg.confidence)
	}
	// 20,000 arrivals at 0.008/ms is 2,500,000 ms, over the default cap.
	if cfg.horizonMs != 1_000_000 || cfg.warmupMs != 100_000 || cfg.cappedFrom != 2_500_000 {
		t.Errorf("horizon/warmup/cappedFrom = %d/%d/%d ms, want 1000000/100000/2500000", cfg.horizonMs, cfg.warmupMs, cfg.cappedFrom)
	}
	explicit, err := makeRunConfig(r, spec.Options{Horizon: 3_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if explicit.horizonMs != 3_000_000 || explicit.cappedFrom != 0 {
		t.Errorf("explicit horizon = %d ms, cappedFrom %d; want 3000000 and not capped", explicit.horizonMs, explicit.cappedFrom)
	}

	rs := mustResolve(t, unitSeconds, nil)
	scfg, err := makeRunConfig(rs, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if scfg.scale != 1000 || scfg.horizonMs != 1_000_000 || scfg.warmupMs != 100_000 || scfg.cappedFrom != 20_000_000 {
		t.Errorf("seconds defaults = scale %v horizon %d warmup %d, want 1000/1000000/100000 capped from 20000000",
			scfg.scale, scfg.horizonMs, scfg.warmupMs)
	}
}

// TestUnitConversion uses deterministic arrivals and service in seconds:
// one job every second, 100 ms of service, so every reported value has a
// closed form and the CI is degenerate.
func TestUnitConversion(t *testing.T) {
	r := mustResolve(t, unitSeconds, nil)
	res, err := (Backend{}).Solve(r, spec.Options{
		Seed: 7, Replications: 2, Horizon: 10, Warmup: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != spec.Estimate {
		t.Errorf("Kind = %q, want %q", res.Kind, spec.Estimate)
	}
	for _, m := range res.Measures {
		if m.Lo != m.Value || m.Hi != m.Value {
			t.Errorf("%s %s/%s: deterministic run has Value %v Lo %v Hi %v, want a degenerate CI",
				m.Name, m.Station, m.Class, m.Value, m.Lo, m.Hi)
		}
	}

	want := []struct {
		station, class, name string
		v                    float64
	}{
		{"q", "", spec.Utilization, 0.1},
		{"q", "job", spec.Throughput, 1},
		{"q", "job", spec.QueueLen, 0.1},
		{"q", "job", spec.ResponseTime, 0.1},
		{"", "job", spec.ResponseTime, 0.1},
		{"", "job", spec.Throughput, 1},
	}
	for _, w := range want {
		m := find(t, res, w.station, w.class, w.name)
		// The time average includes both window endpoints, so a whole-ms
		// sample can land on a service boundary; 2e-4 is far below the
		// unit-conversion error of 1000x this test is guarding against.
		if math.Abs(m.Value-w.v) > 2e-4 {
			t.Errorf("%s %s/%s = %v, want %v (spec seconds)", w.name, w.station, w.class, m.Value, w.v)
		}
	}
}

func TestMeasureOrderAndBlocking(t *testing.T) {
	const src = `{
  "name": "order", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.01}}],
  "stations": [{"name": "q", "servers": 1, "capacity": 10,
    "service": {"job": {"dist": "exp", "mean": 10}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`
	r := mustResolve(t, src, nil)
	res, err := (Backend{}).Solve(r, spec.Options{Seed: 1, Replications: 1, Horizon: 2000, Warmup: 200})
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ station, class, name string }
	want := []key{
		{"q", "", spec.Utilization},
		{"q", "job", spec.Throughput},
		{"q", "job", spec.QueueLen},
		{"q", "job", spec.ResponseTime},
		{"q", "", spec.Blocking},
		{"", "job", spec.ResponseTime},
		{"", "job", spec.Throughput},
	}
	if len(res.Measures) != len(want) {
		t.Fatalf("got %d measures, want %d: %+v", len(res.Measures), len(want), res.Measures)
	}
	for i, w := range want {
		got := res.Measures[i]
		if got.Station != w.station || got.Class != w.class || got.Name != w.name {
			t.Errorf("measure %d = %s %s/%s, want %s %s/%s",
				i, got.Name, got.Station, got.Class, w.name, w.station, w.class)
		}
	}
	if !contains(res.Measures[4].Lo, res.Measures[4].Hi, 0) {
		t.Errorf("blocking CI = [%v, %v], want it to contain 0 at this low load",
			res.Measures[4].Lo, res.Measures[4].Hi)
	}
}

func TestDeterministicForSeed(t *testing.T) {
	const src = `{
  "name": "det", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.005}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 100}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`
	r := mustResolve(t, src, nil)
	opt := spec.Options{Seed: 42, Replications: 2, Horizon: 20_000, Warmup: 2_000}
	a, err := (Backend{}).Solve(r, opt)
	if err != nil {
		t.Fatal(err)
	}
	b, err := (Backend{}).Solve(r, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("two runs with seed %d differ:\n%+v\n%+v", opt.Seed, a, b)
	}
}

func TestLowServiceNote(t *testing.T) {
	const src = `{
  "name": "low", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 5}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`
	r := mustResolve(t, src, nil)
	res, err := (Backend{}).Solve(r, spec.Options{Seed: 1, Replications: 1, Horizon: 1000, Warmup: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "10 ms") || !strings.Contains(res.Notes[0], "5 ms") {
		t.Errorf("Notes = %v, want one note naming the 5 ms service and the 10 ms clock", res.Notes)
	}
}

// TestClassRouting exercises the RouteByClass path: two closed classes leave
// s1 for different stations, so their rows differ but each is deterministic.
func TestClassRouting(t *testing.T) {
	const src = `{
  "name": "route-by-class", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "s1"},
    {"name": "b", "population": 2, "ref_station": "s1"}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "service": {
      "a": {"dist": "exp", "mean": 10}, "b": {"dist": "exp", "mean": 10}}},
    {"name": "s2", "servers": 1, "service": {"a": {"dist": "exp", "mean": 10}}},
    {"name": "s3", "servers": 1, "service": {"b": {"dist": "exp", "mean": 10}}}
  ],
  "routing": {
    "a": {"s1": {"s2": 1}, "s2": {"s1": 1}},
    "b": {"s1": {"s3": 1}, "s3": {"s1": 1}}
  }
}`
	r := mustResolve(t, src, nil)
	res, err := (Backend{}).Solve(r, spec.Options{Seed: 3, Replications: 1, Horizon: 2000, Warmup: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"a", "b"} {
		if m := find(t, res, "", c, spec.ResponseTime); !(m.Value > 0) {
			t.Errorf("class %q network response_time = %v, want > 0", c, m.Value)
		}
		if m := find(t, res, "s1", c, spec.Throughput); !(m.Value > 0) {
			t.Errorf("class %q s1 throughput = %v, want > 0", c, m.Value)
		}
	}
}

// TestSplitSource exercises the ingress router used when an open class's
// Source row names more than one station.
func TestSplitSource(t *testing.T) {
	const src = `{
  "name": "split-source", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.01}}],
  "stations": [
    {"name": "s1", "servers": 1, "service": {"job": {"dist": "exp", "mean": 10}}},
    {"name": "s2", "servers": 1, "service": {"job": {"dist": "exp", "mean": 10}}}
  ],
  "routing": {"job": {
    "source": {"s1": 0.5, "s2": 0.5},
    "s1": {"sink": 1}, "s2": {"sink": 1}
  }}
}`
	r := mustResolve(t, src, nil)
	res, err := (Backend{}).Solve(r, spec.Options{Seed: 4, Replications: 1, Horizon: 2000, Warmup: 200})
	if err != nil {
		t.Fatal(err)
	}
	if m := find(t, res, "", "job", spec.Throughput); !(m.Value > 0) {
		t.Errorf("network throughput = %v, want > 0", m.Value)
	}
	for _, station := range []string{"s1", "s2"} {
		if m := find(t, res, station, "job", spec.Throughput); !(m.Value > 0) {
			t.Errorf("%s throughput = %v, want > 0", station, m.Value)
		}
	}
}

// TestServiceDistributionKinds runs every spec distribution through the
// service path so a missing or invalid sampler fails here, not in a backend
// caller.
func TestServiceDistributionKinds(t *testing.T) {
	kinds := []string{
		`{"dist": "exp", "mean": 50}`,
		`{"dist": "det", "mean": 50}`,
		`{"dist": "erlang", "k": 2, "mean": 50}`,
		`{"dist": "uniform", "min": 25, "max": 75}`,
		`{"dist": "lognormal", "mean": 50, "scv": 1}`,
		`{"dist": "hyperexp", "mean": 50, "scv": 4}`,
	}
	for _, dist := range kinds {
		t.Run(dist, func(t *testing.T) {
			src := fmt.Sprintf(`{
  "name": "dist-kind", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.01}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": %s}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`, dist)
			r := mustResolve(t, src, nil)
			res, err := (Backend{}).Solve(r, spec.Options{Seed: 5, Replications: 1, Horizon: 20_000, Warmup: 1_000})
			if err != nil {
				t.Fatal(err)
			}
			if m := find(t, res, "q", "job", spec.ResponseTime); !(m.Value > 0) {
				t.Errorf("station response_time = %v, want > 0", m.Value)
			}
		})
	}
}
