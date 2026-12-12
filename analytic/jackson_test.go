package analytic

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
)

const lcfsOpen = `{
  "name": "lcfs", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "discipline": "lcfs-pr", "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

const closedExp = `{
  "name": "closed-exp", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`

const detOpen = `{
  "name": "det", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 1, "service": {"a": {"dist": "det", "mean": 1}}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

const unequalOpen = `{
  "name": "unequal", "time_unit": "ms",
  "classes": [
    {"name": "a", "arrival": {"dist": "exp", "rate": 0.1}},
    {"name": "b", "arrival": {"dist": "exp", "rate": 0.1}}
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

const psTwoServers = `{
  "name": "ps2", "time_unit": "ms",
  "classes": [{"name": "a", "arrival": {"dist": "exp", "rate": 0.1}}],
  "stations": [{"name": "q", "servers": 2, "discipline": "ps", "service": {"a": {"dist": "uniform", "min": 0.5, "max": 1.5}}}],
  "routing": {"a": {"source": {"q": 1}, "q": {"sink": 1}}}
}`

const delayOpen = `{
  "name": "delay", "time_unit": "ms",
  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
  "stations": [{"name": "d", "servers": 0, "service": {"job": {"dist": "uniform", "min": 0.5, "max": 1.5}}}],
  "routing": {"job": {"source": {"d": 1}, "d": {"sink": 1}}}
}`

// TestJacksonWebTier checks the feedback network against the hand-derived
// M/M/1, M/M/4, and M/M/1 values.
func TestJacksonWebTier(t *testing.T) {
	r := mustResolve(t, webTier, nil)
	res := mustSolve(t, Jackson{}, r)
	if res.Kind != spec.Exact {
		t.Errorf("Kind = %q, want %q", res.Kind, spec.Exact)
	}

	// Visits solve v_lb = 1, v_app = 1 + 0.7·v_app, v_db = 0.7·v_app, so
	// v_app = 1/0.3 and v_db = 0.7/0.3. External λ = 0.008/ms.
	//
	// lb: ρ = 0.008·10 = 0.08, L = ρ/(1−ρ) = 0.08/0.92 = 0.08695652,
	//     R = L/λ = 10.86956522.
	// app: λ_app = 0.008/0.3, offered load a = λ_app·30 = 0.8. For c = 4,
	//     C = [a⁴/4!·4/(4−a)] / [Σ_{k=0}^{3} aᵏ/k! + a⁴/4!·4/(4−a)]
	//       = 0.02133333 / (2.20533333 + 0.02133333) = 0.00958084,
	//     Lq = C·a/(4−a) = 0.00239521, L = 0.8 + Lq = 0.80239521,
	//     R = L/λ_app = 30.08982036.
	// db: λ_db = 0.008·0.7/0.3, ρ = λ_db·20 = 0.37333333,
	//     L = ρ/(1−ρ) = 0.59574468, R = L/λ_db = 31.91489362.
	// Network R = 10.86956522 + (1/0.3)·30.08982036
	//           + (0.7/0.3)·31.91489362 = 185.63705.
	// The validation suite's simulated 95% CI for this network is
	// [183.10, 186.51], which contains this exact value.
	rhoLB := 0.008 * 10
	lbL := rhoLB / (1 - rhoLB)
	lbR := lbL / 0.008

	lamApp := 0.008 / 0.3
	a := lamApp * 30
	top := math.Pow(a, 4) / 24 * 4 / (4 - a)
	sum := 1 + a + a*a/2 + a*a*a/6
	appC := top / (sum + top)
	appLq := appC * a / (4 - a)
	appL := a + appLq
	appR := appL / lamApp

	lamDB := 0.008 * 0.7 / 0.3
	rhoDB := lamDB * 20
	dbL := rhoDB / (1 - rhoDB)
	dbR := dbL / lamDB
	netR := lbR + (1/0.3)*appR + (0.7/0.3)*dbR

	wantExact(t, find(t, res, "lb", "", spec.Utilization), rhoLB)
	wantExact(t, find(t, res, "app", "", spec.Utilization), a/4)
	wantExact(t, find(t, res, "db", "", spec.Utilization), rhoDB)
	wantExact(t, find(t, res, "lb", "req", spec.Throughput), 0.008)
	wantExact(t, find(t, res, "app", "req", spec.Throughput), lamApp)
	wantExact(t, find(t, res, "db", "req", spec.Throughput), lamDB)
	wantExact(t, find(t, res, "lb", "req", spec.QueueLen), lbL)
	wantExact(t, find(t, res, "app", "req", spec.QueueLen), appL)
	wantExact(t, find(t, res, "db", "req", spec.QueueLen), dbL)
	wantExact(t, find(t, res, "lb", "req", spec.ResponseTime), lbR)
	wantExact(t, find(t, res, "app", "req", spec.ResponseTime), appR)
	wantExact(t, find(t, res, "db", "req", spec.ResponseTime), dbR)
	wantExact(t, find(t, res, "", "req", spec.Throughput), 0.008)
	if got := find(t, res, "", "req", spec.ResponseTime).Value; math.Abs(got-185.6371) > 1e-3 {
		t.Errorf("network response_time = %.7f, want 185.6371 ± 0.001", got)
	}
	wantExact(t, find(t, res, "", "req", spec.ResponseTime), netR)

	wantOrder(t, res, []measureKey{
		{"lb", "", spec.Utilization},
		{"lb", "req", spec.Throughput},
		{"lb", "req", spec.QueueLen},
		{"lb", "req", spec.ResponseTime},
		{"app", "", spec.Utilization},
		{"app", "req", spec.Throughput},
		{"app", "req", spec.QueueLen},
		{"app", "req", spec.ResponseTime},
		{"db", "", spec.Utilization},
		{"db", "req", spec.Throughput},
		{"db", "req", spec.QueueLen},
		{"db", "req", spec.ResponseTime},
		{"", "req", spec.ResponseTime},
		{"", "req", spec.Throughput},
	})
}

// TestJacksonMM1 checks the textbook M/M/1 at ρ = 0.8.
func TestJacksonMM1(t *testing.T) {
	r := mustResolve(t, mm1, nil)
	res := mustSolve(t, Jackson{}, r)

	// λ = 0.8, mean service = 1, so ρ = 0.8 and L = 0.8/0.2 = 4,
	// R = L/λ = 5, and the station throughput is λ = 0.8.
	wantExact(t, find(t, res, "q", "", spec.Utilization), 0.8)
	wantExact(t, find(t, res, "q", "job", spec.Throughput), 0.8)
	wantExact(t, find(t, res, "q", "job", spec.QueueLen), 4)
	wantExact(t, find(t, res, "q", "job", spec.ResponseTime), 5)
	wantExact(t, find(t, res, "", "job", spec.Throughput), 0.8)
	wantExact(t, find(t, res, "", "job", spec.ResponseTime), 5)
}

// TestJacksonPS checks that a single-server PS station is insensitive to the
// service distribution. At λ = 0.5 and mean 1, ρ = 0.5 and L = 1.
func TestJacksonPS(t *testing.T) {
	for _, tc := range []struct{ name, service string }{
		{"uniform", `{"dist": "uniform", "min": 0.5, "max": 1.5}`},
		{"deterministic", `{"dist": "det", "mean": 1}`},
		{"erlang-2", `{"dist": "erlang", "k": 2, "mean": 1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`{
			  "name": "ps", "time_unit": "ms",
			  "classes": [{"name": "job", "arrival": {"dist": "exp", "rate": 0.5}}],
			  "stations": [{"name": "q", "servers": 1, "discipline": "ps", "service": {"job": %s}}],
			  "routing": {"job": {"source": {"q": 1}, "q": {"sink": 1}}}
			}`, tc.service)
			r := mustResolve(t, src, nil)
			res := mustSolve(t, Jackson{}, r)

			// λ = 0.5, mean service = 1, ρ = 0.5. PS is distribution
			// insensitive: L = ρ/(1−ρ) = 1, R = L/λ = 2, U = 0.5.
			wantExact(t, find(t, res, "q", "", spec.Utilization), 0.5)
			wantExact(t, find(t, res, "q", "job", spec.Throughput), 0.5)
			wantExact(t, find(t, res, "q", "job", spec.QueueLen), 1)
			wantExact(t, find(t, res, "q", "job", spec.ResponseTime), 2)
			wantExact(t, find(t, res, "", "job", spec.Throughput), 0.5)
			wantExact(t, find(t, res, "", "job", spec.ResponseTime), 2)
		})
	}
}

// TestJacksonMulticlass checks that two classes sharing an FCFS exponential
// station see the total M/M/1 queue and split it by load.
func TestJacksonMulticlass(t *testing.T) {
	r := mustResolve(t, multiclassOpen, nil)
	res := mustSolve(t, Jackson{}, r)

	// λ = 0.2 + 0.3 = 0.5 and mean service = 1, so the station is M/M/1 at
	// ρ = 0.5 with L = 1 and R = 2. Load shares are 0.2/0.5 = 0.4 and
	// 0.3/0.5 = 0.6, so L_a = 0.4, L_b = 0.6. Both classes have the same
	// per-visit response time 2, and each station throughput is its arrival
	// rate.
	wantExact(t, find(t, res, "q", "", spec.Utilization), 0.5)
	wantExact(t, find(t, res, "q", "a", spec.Throughput), 0.2)
	wantExact(t, find(t, res, "q", "b", spec.Throughput), 0.3)
	wantExact(t, find(t, res, "q", "a", spec.QueueLen), 0.4)
	wantExact(t, find(t, res, "q", "b", spec.QueueLen), 0.6)
	if total := find(t, res, "q", "a", spec.QueueLen).Value + find(t, res, "q", "b", spec.QueueLen).Value; math.Abs(total-1) > 1e-9 {
		t.Errorf("total station queue_len = %v, want the M/M/1 value 1", total)
	}
	wantExact(t, find(t, res, "q", "a", spec.ResponseTime), 2)
	wantExact(t, find(t, res, "q", "b", spec.ResponseTime), 2)
	wantExact(t, find(t, res, "", "a", spec.Throughput), 0.2)
	wantExact(t, find(t, res, "", "b", spec.Throughput), 0.3)
	wantExact(t, find(t, res, "", "a", spec.ResponseTime), 2)
	wantExact(t, find(t, res, "", "b", spec.ResponseTime), 2)

	wantOrder(t, res, []measureKey{
		{"q", "", spec.Utilization},
		{"q", "a", spec.Throughput},
		{"q", "a", spec.QueueLen},
		{"q", "a", spec.ResponseTime},
		{"q", "b", spec.Throughput},
		{"q", "b", spec.QueueLen},
		{"q", "b", spec.ResponseTime},
		{"", "a", spec.ResponseTime},
		{"", "a", spec.Throughput},
		{"", "b", spec.ResponseTime},
		{"", "b", spec.Throughput},
	})
}

// TestJacksonDelayStation checks the infinite-server case: L = λ·mean and
// there is no per-server utilization.
func TestJacksonDelayStation(t *testing.T) {
	r := mustResolve(t, delayOpen, nil)
	res := mustSolve(t, Jackson{}, r)

	// λ = 0.5 and uniform mean = (0.5 + 1.5)/2 = 1, so L = 0.5 and the
	// per-visit response time is the service mean, 1.
	wantExact(t, find(t, res, "d", "job", spec.Throughput), 0.5)
	wantExact(t, find(t, res, "d", "job", spec.QueueLen), 0.5)
	wantExact(t, find(t, res, "d", "job", spec.ResponseTime), 1)
	wantExact(t, find(t, res, "", "job", spec.Throughput), 0.5)
	wantExact(t, find(t, res, "", "job", spec.ResponseTime), 1)
	for _, m := range res.Measures {
		if m.Name == spec.Utilization {
			t.Errorf("delay station emitted utilization %+v", m)
		}
	}
}

func TestJacksonRefusals(t *testing.T) {
	cases := []struct {
		name, src, element, reason string
	}{
		{"closed class", closedExp, "class a", "every class open"},
		{"capacity", cappedOpen, "station q", "finite capacity"},
		{"non-exponential FCFS", detOpen, "station q", "FCFS needs exponential service with the same mean for every class (BCMP)"},
		{"unequal FCFS means", unequalOpen, "station q", "FCFS needs exponential service with the same mean for every class (BCMP)"},
		{"PS with two servers", psTwoServers, "station q", "PS needs one server"},
		{"LCFS-PR", lcfsOpen, "station q", "does not support the lcfs-pr"},
		{"priority", priorityOpen, "station q", "does not support the priority"},
		{"non-Poisson arrivals", strings.Replace(mm1, `"arrival": {"dist": "exp", "rate": 0.8}`, `"arrival": {"dist": "erlang", "k": 2, "rate": 0.8}`, 1), "class job", "Poisson"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mustResolve(t, tc.src, nil)
			refs := (Jackson{}).Check(r)
			if len(refs) != 1 {
				t.Fatalf("Check = %+v, want one refusal", refs)
			}
			if refs[0].Element != tc.element {
				t.Errorf("Element = %q, want %q", refs[0].Element, tc.element)
			}
			if !strings.Contains(refs[0].Reason, tc.reason) {
				t.Errorf("Reason = %q, want it to contain %q", refs[0].Reason, tc.reason)
			}
		})
	}
}
