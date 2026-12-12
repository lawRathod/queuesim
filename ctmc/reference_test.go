package ctmc

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/analytic"
	"github.com/lawRathod/queuesim/spec"
)

const repair = `{
  "name": "repair", "time_unit": "ms",
  "classes": [{"name": "machine", "population": 10, "ref_station": "life"}],
  "stations": [
    {"name": "life", "servers": 0, "service": {"machine": {"dist": "exp", "mean": 1000}}},
    {"name": "fix",  "servers": 2, "service": {"machine": {"dist": "exp", "mean": 100}}}
  ],
  "routing": {"machine": {"life": {"fix": 1}, "fix": {"life": 1}}}
}`

func TestMachineRepair(t *testing.T) {
	r := mustResolve(t, repair, nil)
	res := mustSolve(t, r, spec.Options{})
	wantValue(t, find(t, res, "fix", "machine", spec.QueueLen), 1.0386378186, 1e-8)
	wantValue(t, find(t, res, "fix", "machine", spec.Throughput), 0.0089613622, 1e-8)
	wantValue(t, find(t, res, "fix", "machine", spec.ResponseTime), 115.9017789488, 1e-8)
	wantValue(t, find(t, res, "fix", "", spec.Utilization), 0.4480681091, 1e-8)
	wantValue(t, find(t, res, "", "machine", spec.Throughput), 0.0089613622, 1e-8)
	wantValue(t, find(t, res, "", "machine", spec.ResponseTime), 115.9017789488, 1e-8)
	wantValue(t, find(t, res, "life", "machine", spec.ResponseTime), 1000, 1e-8)
}

const central = `{
  "name": "central", "time_unit": "s",
  "parameters": {"users": 5},
  "classes": [{"name": "user", "population": "$users", "ref_station": "term"}],
  "stations": [
    {"name": "term",  "servers": 0, "service": {"user": {"dist": "exp", "mean": 5}}},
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

func TestCentralServer(t *testing.T) {
	r := mustResolve(t, central, nil)
	res := mustSolve(t, r, spec.Options{})
	wantValue(t, find(t, res, "", "user", spec.Throughput), 0.8920494975, 1e-9)
	wantValue(t, find(t, res, "", "user", spec.ResponseTime), 0.6050701382, 1e-9)
	wantValue(t, find(t, res, "cpu", "user", spec.QueueLen), 0.2069284744, 1e-9)
	wantValue(t, find(t, res, "disk1", "user", spec.QueueLen), 0.1834136174, 1e-9)
	wantValue(t, find(t, res, "disk2", "user", spec.QueueLen), 0.1494104209, 1e-9)
	compareWithMVA(t, r, res)
}

const twoClassClosed = `{
  "name": "two-class-closed", "time_unit": "s",
  "parameters": {"pop_a": 2, "pop_b": 3},
  "classes": [
    {"name": "a", "population": "$pop_a", "ref_station": "s1"},
    {"name": "b", "population": "$pop_b", "ref_station": "s1"}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "discipline": "ps", "service": {
      "a": {"dist": "exp", "mean": 0.1},
      "b": {"dist": "exp", "mean": 0.4}
    }},
    {"name": "s2", "servers": 1, "discipline": "ps", "service": {
      "a": {"dist": "exp", "mean": 0.3},
      "b": {"dist": "exp", "mean": 0.2}
    }}
  ],
  "routing": {
    "a": {"s1": {"s2": 1}, "s2": {"s1": 1}},
    "b": {"s1": {"s2": 1}, "s2": {"s1": 1}}
  }
}`

func TestTwoClassClosed(t *testing.T) {
	r := mustResolve(t, twoClassClosed, nil)
	res := mustSolve(t, r, spec.Options{})
	wantValue(t, find(t, res, "", "a", spec.Throughput), 1.8014184397, 1e-9)
	wantValue(t, find(t, res, "", "b", spec.Throughput), 1.7304964539, 1e-9)
	compareWithMVA(t, r, res)
}

func compareWithMVA(t *testing.T, r *spec.Resolved, got *spec.Result) {
	t.Helper()
	mva := analytic.MVA{}
	if refs := mva.Check(r); len(refs) > 0 {
		t.Fatalf("mva refuses the comparison spec: %+v", refs)
	}
	want, err := mva.Solve(r, spec.Options{})
	if err != nil {
		t.Fatal(err)
	}
	compareMeasures(t, got, want)
}

func compareMeasures(t *testing.T, got, want *spec.Result) {
	t.Helper()
	type key struct{ station, class, name string }
	wantByKey := make(map[key]spec.Measure, len(want.Measures))
	for _, m := range want.Measures {
		wantByKey[key{m.Station, m.Class, m.Name}] = m
	}
	if len(got.Measures) != len(want.Measures) {
		t.Errorf("ctmc has %d measures, comparison backend has %d", len(got.Measures), len(want.Measures))
	}
	for _, m := range got.Measures {
		w, ok := wantByKey[key{m.Station, m.Class, m.Name}]
		if !ok {
			t.Errorf("comparison backend has no %s measure for station %q class %q", m.Name, m.Station, m.Class)
			continue
		}
		if math.Abs(m.Value-w.Value) > 1e-9*math.Max(1, math.Abs(w.Value)) {
			t.Errorf("%s %s/%s: ctmc %.12g, comparison %.12g", m.Name, m.Station, m.Class, m.Value, w.Value)
		}
	}
}

const me2 = `{
  "name": "me2", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "erlang", "k": 2, "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestME2Truncated(t *testing.T) {
	r := mustResolve(t, me2, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 200})
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 0.875, 1e-6)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 1.75, 1e-6)
	if mass := truncationMass(t, res); mass >= 1e-9 {
		t.Errorf("truncation mass = %g, want < 1e-9", mass)
	}
}

const mh2 = `{
  "name": "mh2", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "hyperexp", "mean": 1, "scv": 4}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestMH2Truncated(t *testing.T) {
	r := mustResolve(t, mh2, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 400})
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 1.75, 1e-4)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 3.5, 1e-4)
	if mass := truncationMass(t, res); mass >= 1e-9 {
		t.Errorf("truncation mass = %g, want < 1e-9", mass)
	}
}

const priority = `{
  "name": "priority", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.3}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.4}}
  ],
  "stations": [{"name": "q", "servers": 1, "discipline": "priority", "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }, "priority": {"a": 0, "b": 1}}],
  "routing": {
    "a": {"source": {"q": 1}, "q": {"sink": 1}},
    "b": {"source": {"q": 1}, "q": {"sink": 1}}
  }
}`

func TestPriorityTruncated(t *testing.T) {
	r := mustResolve(t, priority, nil)
	res := mustSolve(t, r, spec.Options{Truncation: 150})
	wantValue(t, find(t, res, "q", "a", spec.QueueLen), 0.4285714286, 1e-6)
	wantValue(t, find(t, res, "q", "b", spec.QueueLen), 1.9047619048, 1e-6)
	wantValue(t, find(t, res, "q", "", spec.Utilization), 0.7, 1e-6)
	wantValue(t, find(t, res, "", "a", spec.Throughput), 0.3, 1e-6)
	wantValue(t, find(t, res, "", "b", spec.Throughput), 0.4, 1e-6)
}

const mm1Open = `{
  "name": "mm1-open", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.8}}],
  "stations": [{"name": "q", "servers": 1, "service": {"job": {"dist": "exp", "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestOpenNeedsTruncation(t *testing.T) {
	r := mustResolve(t, mm1Open, nil)
	b := Backend{}
	if refs := b.Check(r); len(refs) > 0 {
		t.Fatalf("Check refused an open unbounded station without Options: %+v", refs)
	}
	_, err := b.Solve(r, spec.Options{})
	if err == nil {
		t.Fatal("Solve accepted an open unbounded station with Truncation 0")
	}
	if !strings.Contains(err.Error(), "q") && !strings.Contains(err.Error(), "job") {
		t.Errorf("error %q names neither the station nor the class", err)
	}
	res := mustSolve(t, r, spec.Options{Truncation: 100})
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 4.0, 1e-6)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 5.0, 1e-6)
	wantValue(t, find(t, res, "", "job", spec.Throughput), 0.8, 1e-6)
	if mass := truncationMass(t, res); mass >= 1e-9 {
		t.Errorf("truncation mass = %g, want < 1e-9", mass)
	}
}

func truncationMass(t *testing.T, res *spec.Result) float64 {
	t.Helper()
	const marker = "mass at the truncation boundary = "
	for _, note := range res.Notes {
		i := strings.Index(note, marker)
		if i < 0 {
			continue
		}
		fields := strings.Fields(note[i+len(marker):])
		if len(fields) == 0 {
			t.Fatalf("truncation note has no number: %q", note)
		}
		v, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			t.Fatalf("truncation note %q: %v", note, err)
		}
		return v
	}
	t.Fatalf("no truncation note in %v", res.Notes)
	return 0
}

func wantRefusal(t *testing.T, r *spec.Resolved, element, reason string) {
	t.Helper()
	refs := (Backend{}).Check(r)
	if len(refs) == 0 {
		t.Fatalf("ctmc accepted %q", r.Name)
	}
	for _, ref := range refs {
		if strings.Contains(ref.Element, element) && strings.Contains(ref.Reason, reason) {
			return
		}
	}
	t.Fatalf("refusals %+v do not name %q with reason containing %q", refs, element, reason)
}

func TestRefusals(t *testing.T) {
	one := func(station string) string {
		return fmt.Sprintf(`{
  "name": "one", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [%s],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`, station)
	}

	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 1, "service": {"a": {"dist": "det", "mean": 1}}}`), nil), "station q", "det")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 1, "service": {"a": {"dist": "uniform", "min": 0, "max": 2}}}`), nil), "station q", "uniform")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 1, "service": {"a": {"dist": "lognormal", "mean": 1, "scv": 2}}}`), nil), "station q", "lognormal")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 1, "discipline": "lcfs-pr", "service": {"a": {"dist": "exp", "mean": 1}}}`), nil), "station q", "lcfs-pr")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 2, "discipline": "ps", "service": {"a": {"dist": "exp", "mean": 1}}}`), nil), "station q", "one server")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 2, "discipline": "priority", "service": {"a": {"dist": "exp", "mean": 1}}, "priority": {"a": 0}}`), nil), "station q", "one server")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 1, "discipline": "priority", "service": {"a": {"dist": "erlang", "k": 2, "mean": 1}}, "priority": {"a": 0}}`), nil), "station q", "exponential")
	wantRefusal(t, mustResolve(t, one(`{"name": "q", "servers": 0, "service": {"a": {"dist": "det", "mean": 1}}}`), nil), "station q", "det")

	erlangArrivals := strings.Replace(one(`{"name": "q", "servers": 1, "capacity": 5, "service": {"a": {"dist": "exp", "mean": 1}}}`), `"arrival": {"dist": "exp", "rate": 0.1}`, `"arrival": {"dist": "erlang", "k": 2, "rate": 0.1}`, 1)
	wantRefusal(t, mustResolve(t, erlangArrivals, nil), "class a", "Poisson")

	twoMeans := `{
  "name": "two-means", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.1}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.2}}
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
	twoMeansResolved := mustResolve(t, twoMeans, nil)
	if refs := (Backend{}).Check(twoMeansResolved); len(refs) > 0 {
		t.Fatalf("Check still refuses different FCFS means: %+v", refs)
	}

	twoKinds := strings.Replace(twoMeans, `"b": {"dist": "exp", "mean": 2}`, `"b": {"dist": "erlang", "k": 2, "mean": 1}`, 1)
	twoKindsResolved := mustResolve(t, twoKinds, nil)
	if refs := (Backend{}).Check(twoKindsResolved); len(refs) > 0 {
		t.Fatalf("Check still refuses mixed FCFS service kinds: %+v", refs)
	}

	twoMeansDet := strings.Replace(twoMeans, `"b": {"dist": "exp", "mean": 2}`, `"b": {"dist": "det", "mean": 2}`, 1)
	wantRefusal(t, mustResolve(t, twoMeansDet, nil), "station q", "det")

	closedCapped := `{
  "name": "closed-capped", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "capacity": 2, "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`
	wantRefusal(t, mustResolve(t, closedCapped, nil), "station q", "closed")

	r := mustResolve(t, mm1Open, nil)
	_, err := (Backend{}).Solve(r, spec.Options{Truncation: 100, MaxStates: 1})
	if err == nil || !strings.Contains(err.Error(), "MaxStates") {
		t.Fatalf("tiny MaxStates error = %v, want it to mention MaxStates", err)
	}
}

func TestMeasureOrder(t *testing.T) {
	r := mustResolve(t, mm1k, nil)
	res := mustSolve(t, r, spec.Options{})
	want := []struct{ station, class, name string }{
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
	for i, m := range res.Measures {
		if m.Station != want[i].station || m.Class != want[i].class || m.Name != want[i].name {
			t.Errorf("measure %d = %s %s/%s, want %s %s/%s", i, m.Name, m.Station, m.Class, want[i].name, want[i].station, want[i].class)
		}
	}

	centralRes := mustSolve(t, mustResolve(t, central, nil), spec.Options{})
	wantCentral := []struct{ station, class, name string }{
		{"term", "user", spec.Throughput},
		{"term", "user", spec.QueueLen},
		{"term", "user", spec.ResponseTime},
		{"cpu", "", spec.Utilization},
		{"cpu", "user", spec.Throughput},
		{"cpu", "user", spec.QueueLen},
		{"cpu", "user", spec.ResponseTime},
		{"disk1", "", spec.Utilization},
		{"disk1", "user", spec.Throughput},
		{"disk1", "user", spec.QueueLen},
		{"disk1", "user", spec.ResponseTime},
		{"disk2", "", spec.Utilization},
		{"disk2", "user", spec.Throughput},
		{"disk2", "user", spec.QueueLen},
		{"disk2", "user", spec.ResponseTime},
		{"", "user", spec.ResponseTime},
		{"", "user", spec.Throughput},
	}
	if len(centralRes.Measures) != len(wantCentral) {
		t.Fatalf("central: got %d measures, want %d", len(centralRes.Measures), len(wantCentral))
	}
	for i, m := range centralRes.Measures {
		if m.Station != wantCentral[i].station || m.Class != wantCentral[i].class || m.Name != wantCentral[i].name {
			t.Errorf("central measure %d = %s %s/%s, want %s %s/%s", i, m.Name, m.Station, m.Class, wantCentral[i].name, wantCentral[i].station, wantCentral[i].class)
		}
	}
}
