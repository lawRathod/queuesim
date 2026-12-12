package analytic

import (
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
)

// webTier is the open feedback network from spec/spec_test.go: lb -> app ->
// db -> app, with 30% of app completions leaving the network.
const webTier = `{
  "name": "web-tier",
  "time_unit": "ms",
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

// centralServer is the closed central-server model from spec/spec_test.go.
// Visits are term 1, cpu 10, disk1 6, disk2 3, so the demands are term 5 s,
// cpu 0.2 s, disk1 0.18 s, and disk2 0.15 s. The population is a parameter so
// the N = 40 case can override it.
const centralServer = `{
  "name": "central", "time_unit": "s",
  "parameters": {"users": 20},
  "classes": [{"name": "user", "population": "$users", "ref_station": "term"}],
  "stations": [
    {"name": "term",  "servers": 0, "service": {"user": {"dist": "exp", "mean": 5}}},
    {"name": "cpu",   "servers": 1, "discipline": "ps", "service": {"user": {"dist": "exp", "mean": 0.02}}},
    {"name": "disk1", "servers": 1, "service": {"user": {"dist": "exp", "mean": 0.03}}},
    {"name": "disk2", "servers": 1, "service": {"user": {"dist": "erlang", "k": 2, "mean": 0.05}}}
  ],
  "routing": {"user": {
    "term": {"cpu": 1},
    "cpu": {"disk1": 0.6, "disk2": 0.3, "term": 0.1},
    "disk1": {"cpu": 1}, "disk2": {"cpu": 1}
  }}
}`

// mm1 is one open class at ρ = 0.8: λ = 0.8/ms and mean service 1 ms.
const mm1 = `{
  "name": "mm1", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.8}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

// multiclassOpen has two classes sharing one FCFS exponential server with the
// same mean 1 ms. Their arrival rates are 0.2/ms and 0.3/ms.
const multiclassOpen = `{
  "name": "two-classes", "time_unit": "ms",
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

// Refusal fixtures. Each isolates the element the backend must name.
const cappedOpen = `{
  "name": "capped", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "capacity": 2, "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

const priorityOpen = `{
  "name": "prio", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "discipline": "priority", "service": {"a": {"dist": "exp", "mean": 1}}, "priority": {"a": 1}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

const twoClosed = `{
  "name": "two-closed", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "q"},
    {"name": "b", "population": 2, "ref_station": "q"}
  ],
  "stations": [{"name": "q", "servers": 1, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }}],
  "routing": {"a": {"q": {"q": 1}}, "b": {"q": {"q": 1}}}
}`

const mixed = `{
  "name": "mixed", "time_unit": "ms",
  "classes": [
    {"name": "open", "arrival": {"dist": "exp", "rate": 0.1}},
    {"name": "closed", "population": 2, "ref_station": "q"}
  ],
  "stations": [{"name": "q", "servers": 1, "service": {
    "open": {"dist": "exp", "mean": 1},
    "closed": {"dist": "exp", "mean": 1}
  }}],
  "routing": {
    "open": {"source": {"q": 1}, "q": {"sink": 1}},
    "closed": {"q": {"q": 1}}
  }
}`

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

func mustSolve(t *testing.T, b spec.Backend, r *spec.Resolved) *spec.Result {
	t.Helper()
	if refs := b.Check(r); len(refs) > 0 {
		t.Fatalf("%s refuses %q: %+v", b.Name(), r.Name, refs)
	}
	res, err := b.Solve(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil {
		t.Fatalf("%s returned a nil result", b.Name())
	}
	if res.Backend != b.Name() {
		t.Errorf("Result.Backend = %q, want %q", res.Backend, b.Name())
	}
	return res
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

func wantExact(t *testing.T, m spec.Measure, want float64) {
	t.Helper()
	if m.Lo != m.Value || m.Hi != m.Value {
		t.Errorf("%s %s/%s: exact measure has Value %v, Lo %v, Hi %v",
			m.Name, m.Station, m.Class, m.Value, m.Lo, m.Hi)
	}
	if math.Abs(m.Value-want) > 1e-9 {
		t.Errorf("%s %s/%s = %.12g, want %.12g", m.Name, m.Station, m.Class, m.Value, want)
	}
}

func wantBound(t *testing.T, m spec.Measure, lo, hi float64) {
	t.Helper()
	if m.Value != m.Lo {
		t.Errorf("%s %s/%s: bound Value %v does not repeat Lo %v", m.Name, m.Station, m.Class, m.Value, m.Lo)
	}
	if !sameNumber(m.Lo, lo) || !sameNumber(m.Hi, hi) {
		t.Errorf("%s %s/%s = [%.12g, %.12g], want [%.12g, %.12g]",
			m.Name, m.Station, m.Class, m.Lo, m.Hi, lo, hi)
	}
}

func sameNumber(got, want float64) bool {
	if math.IsInf(want, 1) {
		return math.IsInf(got, 1)
	}
	if math.IsInf(want, -1) {
		return math.IsInf(got, -1)
	}
	return math.Abs(got-want) <= 1e-9
}

type measureKey struct{ station, class, name string }

func wantOrder(t *testing.T, res *spec.Result, want []measureKey) {
	t.Helper()
	if len(res.Measures) != len(want) {
		t.Errorf("got %d measures, want %d", len(res.Measures), len(want))
	}
	for i := 0; i < len(res.Measures) && i < len(want); i++ {
		m := res.Measures[i]
		got := measureKey{m.Station, m.Class, m.Name}
		if got != want[i] {
			t.Errorf("measure %d = %+v, want %+v", i, got, want[i])
		}
	}
}
