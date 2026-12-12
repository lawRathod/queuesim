package spec

import (
	"errors"
	"math"
	"strings"
	"testing"
)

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

func mustResolve(t *testing.T, src string, over map[string]float64) *Resolved {
	t.Helper()
	s, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Resolve(s, over)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Visits from the traffic equations by hand: app = 1 + db and db = 0.7 app,
// so app = 1/0.3 and db = 0.7/0.3. The db demand 0.7/0.3 × 20 = 46.67 ms is
// the bottleneck the design doc quotes.
func TestWebTierVisitsAndParameters(t *testing.T) {
	r := mustResolve(t, webTier, nil)
	c := r.Classes[0]
	want := []float64{1, 1 / 0.3, 0.7 / 0.3}
	for s, v := range want {
		if !near(c.Visits[s], v) {
			t.Errorf("visits[%s] = %v, want %v", r.Stations[s].Name, c.Visits[s], v)
		}
	}
	if !near(c.Lambda, 0.008) || r.Stations[1].Servers != 4 {
		t.Errorf("parameters not substituted: lambda %v, app servers %d", c.Lambda, r.Stations[1].Servers)
	}
	if d := r.Demand(0, 2); !near(d, 0.7/0.3*20) {
		t.Errorf("db demand = %v", d)
	}

	// An override changes visits; db_share 0.5 means app = 2, db = 1. The
	// sink row must still sum to 1, so 0.5 + 0.3 fails validation.
	if _, err := Resolve(mustParse(t, webTier), map[string]float64{"db_share": 0.5}); err == nil ||
		!strings.Contains(err.Error(), "sum to 0.8") {
		t.Errorf("override that breaks a routing row: err = %v", err)
	}
	r2 := mustResolve(t, webTier, map[string]float64{"db_ms": 10})
	if !near(r2.Stations[2].Service[0].Mean, 10) || !near(r.Stations[2].Service[0].Mean, 20) {
		t.Error("override did not apply, or leaked into the earlier Resolve")
	}
}

func mustParse(t *testing.T, src string) *Spec {
	t.Helper()
	s, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A closed central-server model: cpu → disk1 (0.6), disk2 (0.3), back to
// terminals (0.1). Per terminal visit: cpu 10, disk1 6, disk2 3.
func TestClosedVisits(t *testing.T) {
	r := mustResolve(t, `{
	  "name": "central", "time_unit": "s",
	  "classes": [{"name": "user", "population": 20, "ref_station": "term"}],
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
	}`, nil)
	c := r.Classes[0]
	for s, v := range []float64{1, 10, 6, 3} {
		if !near(c.Visits[s], v) {
			t.Errorf("visits[%s] = %v, want %v", r.Stations[s].Name, c.Visits[s], v)
		}
	}
	if c.Open || c.Population != 20 || c.Ref != 0 {
		t.Errorf("closed class resolved wrong: %+v", c)
	}
	if d := r.Stations[3].Service[0]; d.SCV != 0.5 || !near(d.SecondMoment(), 0.05*0.05*1.5) {
		t.Errorf("erlang-2 moments: %+v", d)
	}
}

func TestUniformMoments(t *testing.T) {
	r := mustResolve(t, `{
	  "name": "mg1", "time_unit": "ms",
	  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.008}}],
	  "stations": [{"name": "q", "servers": 1, "service": {"a": {"dist": "uniform", "min": 50, "max": 150}}}],
	  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
	}`, nil)
	// E[S²] = 100²/12 + 100² = 10,833.3, the figure the M/G/1 validation uses.
	if d := r.Stations[0].Service[0]; !near(d.Mean, 100) || math.Abs(d.SecondMoment()-10833.333333) > 1e-3 {
		t.Errorf("uniform moments: mean %v, E[S²] %v", d.Mean, d.SecondMoment())
	}
}

// Each case must be rejected with a message that names the problem.
func TestValidationErrors(t *testing.T) {
	base := func(classes, stations, routing string) string {
		return `{"name": "x", "time_unit": "ms", "parameters": {"p": 1},
		  "classes": ` + classes + `, "stations": ` + stations + `, "routing": ` + routing + `}`
	}
	open := `[{"name": "a", "arrival": {"dist": "exp", "rate": 0.5}}]`
	one := `[{"name": "q", "servers": 1, "service": {"a": {"dist": "exp", "mean": 1}}}]`
	cases := []struct{ name, src, want string }{
		{"unknown parameter", base(`[{"name": "a", "arrival": {"dist": "exp", "rate": "$nope"}}]`, one,
			`{"a": {"source": {"q": 1}, "q": {"sink": 1}}}`), "unknown parameter $nope"},
		{"row sum", base(open, one, `{"a": {"source": {"q": 1}, "q": {"sink": 0.9}}}`), "sum to 0.9"},
		{"never leaves", base(open, one, `{"a": {"source": {"q": 1}, "q": {"q": 1}}}`), "can never leave"},
		{"no source row", base(open, one, `{"a": {"q": {"sink": 1}}}`), "routing row from source"},
		{"unstable", base(open, `[{"name": "q", "servers": 1, "service": {"a": {"dist": "exp", "mean": 2}}}]`,
			`{"a": {"source": {"q": 1}, "q": {"sink": 1}}}`), "grows without bound"},
		{"no service", base(open, `[{"name": "q", "servers": 1, "service": {}}]`,
			`{"a": {"source": {"q": 1}, "q": {"sink": 1}}}`), "no service entry"},
		{"closed to sink", base(`[{"name": "a", "population": 3, "ref_station": "q"}]`, one,
			`{"a": {"q": {"sink": 1}}}`), "never reaches the sink"},
		{"bad dist", base(open, `[{"name": "q", "servers": 1, "service": {"a": {"dist": "hyperexp", "mean": 1, "scv": 0.5}}}]`,
			`{"a": {"source": {"q": 1}, "q": {"sink": 1}}}`), "scv > 1"},
		{"fractional servers", base(open, `[{"name": "q", "servers": 1.5, "service": {"a": {"dist": "exp", "mean": 1}}}]`,
			`{"a": {"source": {"q": 1}, "q": {"sink": 1}}}`), "whole number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(mustParse(t, tc.src), nil)
			var ve *ValidationError
			if !errors.As(err, &ve) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want a ValidationError containing %q", err, tc.want)
			}
		})
	}
	if _, err := Parse(strings.NewReader(`{"name": "x", "stations_typo": []}`)); err == nil {
		t.Error("unknown field accepted")
	}
	if _, err := Resolve(mustParse(t, webTier), map[string]float64{"nope": 1}); err == nil {
		t.Error("override of a missing parameter accepted")
	}
}
