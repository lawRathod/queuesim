package ctmc

import (
	"math"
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

func mustSolve(t *testing.T, r *spec.Resolved, opt spec.Options) *spec.Result {
	t.Helper()
	b := Backend{}
	if refs := b.Check(r); len(refs) > 0 {
		t.Fatalf("ctmc refuses %q: %+v", r.Name, refs)
	}
	res, err := b.Solve(r, opt)
	if err != nil {
		t.Fatal(err)
	}
	if res == nil {
		t.Fatal("ctmc returned a nil result")
	}
	if res.Backend != "ctmc" || res.Kind != spec.Exact {
		t.Fatalf("result Backend/Kind = %q/%q, want ctmc/exact", res.Backend, res.Kind)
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

func wantValue(t *testing.T, m spec.Measure, want, tol float64) {
	t.Helper()
	if math.Abs(m.Value-want) > tol*math.Max(1, math.Abs(want)) {
		t.Errorf("%s %s/%s = %.12g, want %.12g (tol %g)", m.Name, m.Station, m.Class, m.Value, want, tol)
	}
	if m.Lo != m.Value || m.Hi != m.Value {
		t.Errorf("%s %s/%s: exact measure has Value %v, Lo %v, Hi %v", m.Name, m.Station, m.Class, m.Value, m.Lo, m.Hi)
	}
}

const mm1k = `{
  "name": "mm1k", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.8}}],
  "stations": [{"name": "q", "servers": 1, "capacity": 5, "service": {"job": {"dist": "exp", "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestMM1K(t *testing.T) {
	r := mustResolve(t, mm1k, nil)
	res := mustSolve(t, r, spec.Options{})
	wantValue(t, find(t, res, "q", "", spec.Blocking), 0.0888194987, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 1.8683320323, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.Throughput), 0.7289444011, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 2.5630652070, 1e-9)
	wantValue(t, find(t, res, "q", "", spec.Utilization), 0.7289444011, 1e-9)
	wantValue(t, find(t, res, "", "job", spec.ResponseTime), 2.5630652070, 1e-9)
	wantValue(t, find(t, res, "", "job", spec.Throughput), 0.7289444011, 1e-9)
}

const mmcLoss = `{
  "name": "mmc-loss", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 2}}],
  "stations": [{"name": "q", "servers": 3, "capacity": 3, "service": {"job": {"dist": "exp", "mean": 1}}}],
  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

func TestMMcLoss(t *testing.T) {
	r := mustResolve(t, mmcLoss, nil)
	res := mustSolve(t, r, spec.Options{})
	wantValue(t, find(t, res, "q", "", spec.Blocking), 0.2105263158, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.QueueLen), 1.5789473684, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.Throughput), 1.5789473684, 1e-9)
	wantValue(t, find(t, res, "q", "job", spec.ResponseTime), 1.0, 1e-9)
	wantValue(t, find(t, res, "q", "", spec.Utilization), 0.5263157895, 1e-9)
}
