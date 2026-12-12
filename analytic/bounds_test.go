package analytic

import (
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
)

// TestBoundsWebTier checks the exact utilization and the asymptotic open
// network bounds on the feedback network.
func TestBoundsWebTier(t *testing.T) {
	r := mustResolve(t, webTier, nil)
	res := mustSolve(t, Bounds{}, r)
	if res.Kind != spec.Bound {
		t.Errorf("Kind = %q, want %q", res.Kind, spec.Bound)
	}

	// Visits: v_lb = 1, v_app = 1/0.3, v_db = 0.7/0.3.
	// U_lb = 0.008·10 / 1 = 0.08.
	// U_app = 0.008·(1/0.3)·30 / 4 = 0.2.
	// U_db = 0.008·(0.7/0.3)·20 / 1 = 0.37333333.
	// max U = 0.37333333, so the arrival rate can grow by 1/0.37333333:
	// X_req ∈ [0.008, 0.008/0.37333333 = 0.02142857].
	// R_req ≥ 10 + 30/0.3 + 20·0.7/0.3 = 156.66666667, with no finite upper
	// bound without distribution assumptions.
	wantExact(t, find(t, res, "lb", "", spec.Utilization), 0.08)
	wantExact(t, find(t, res, "app", "", spec.Utilization), 0.2)
	rhoDB := 0.008 * 0.7 / 0.3 * 20
	wantExact(t, find(t, res, "db", "", spec.Utilization), rhoDB)
	wantBound(t, find(t, res, "", "req", spec.Throughput), 0.008, 0.008/rhoDB)
	wantBound(t, find(t, res, "", "req", spec.ResponseTime), 156.66666666666669, math.Inf(1))

	wantOrder(t, res, []measureKey{
		{"lb", "", spec.Utilization},
		{"app", "", spec.Utilization},
		{"db", "", spec.Utilization},
		{"", "req", spec.ResponseTime},
		{"", "req", spec.Throughput},
	})
}

// TestBoundsClosed checks the single-closed-class bounds at two populations.
func TestBoundsClosed(t *testing.T) {
	// Visits: term 1, cpu 10, disk1 6, disk2 3. Demands: term 5 s,
	// cpu 0.2 s, disk1 0.18 s, disk2 0.15 s. Thus Z = 5, D = 0.53,
	// Dmax = max(0.2/1, 0.18/1, 0.15/1) = 0.2.
	//
	// X ≥ N/(N·D + Z), X ≤ min(N/(D + Z), 1/Dmax).
	// R ≥ max(D, N·Dmax − Z), R ≤ N·D.
	//
	// N = 20: X ∈ [20/15.6, min(20/5.53, 5)]
	//            = [1.28205128, 3.61663653],
	//        R ∈ [max(0.53, -1), 10.6] = [0.53, 10.6].
	r20 := mustResolve(t, centralServer, nil)
	res20 := mustSolve(t, Bounds{}, r20)
	wantBound(t, find(t, res20, "", "user", spec.ResponseTime), 0.53, 10.6)
	wantBound(t, find(t, res20, "", "user", spec.Throughput), 1.282051282051282, 3.6166365280289328)
	wantOrder(t, res20, []measureKey{
		{"", "user", spec.ResponseTime},
		{"", "user", spec.Throughput},
	})

	// N = 40: X ∈ [40/26.2, min(40/5.53, 5)] = [1.52671756, 5],
	//        R ∈ [max(0.53, 3), 21.2] = [3, 21.2].
	r40 := mustResolve(t, centralServer, map[string]float64{"users": 40})
	if got := r40.Classes[0].Population; got != 40 {
		t.Fatalf("population override = %d, want 40", got)
	}
	res40 := mustSolve(t, Bounds{}, r40)
	wantBound(t, find(t, res40, "", "user", spec.ResponseTime), 3, 21.2)
	wantBound(t, find(t, res40, "", "user", spec.Throughput), 1.5267175572519083, 5)
}

// TestBoundsMM1 checks an open M/M/1 at ρ = 0.8. The bound backend does not
// assume M/M/1, so only utilization is exact.
func TestBoundsMM1(t *testing.T) {
	r := mustResolve(t, mm1, nil)
	res := mustSolve(t, Bounds{}, r)

	// U = 0.8·1/1 = 0.8. The rate can grow by 1/0.8 = 1.25, so
	// X ∈ [0.8, 1]. The per-visit response time is at least the demand 1,
	// with no finite upper bound.
	wantExact(t, find(t, res, "q", "", spec.Utilization), 0.8)
	wantBound(t, find(t, res, "", "job", spec.Throughput), 0.8, 1)
	wantBound(t, find(t, res, "", "job", spec.ResponseTime), 1, math.Inf(1))
}

// TestBoundsMulticlass checks that the station utilization sums the class
// loads and that each class's network interval uses that total.
func TestBoundsMulticlass(t *testing.T) {
	r := mustResolve(t, multiclassOpen, nil)
	res := mustSolve(t, Bounds{}, r)

	// U = (0.2 + 0.3)·1/1 = 0.5, so the common growth factor is 1/0.5 = 2.
	// Class a: X ∈ [0.2, 0.4]; class b: X ∈ [0.3, 0.6].
	// Both see a per-visit demand of 1, so R ≥ 1.
	wantExact(t, find(t, res, "q", "", spec.Utilization), 0.5)
	wantBound(t, find(t, res, "", "a", spec.Throughput), 0.2, 0.4)
	wantBound(t, find(t, res, "", "b", spec.Throughput), 0.3, 0.6)
	wantBound(t, find(t, res, "", "a", spec.ResponseTime), 1, math.Inf(1))
	wantBound(t, find(t, res, "", "b", spec.ResponseTime), 1, math.Inf(1))
}

func TestBoundsRefusals(t *testing.T) {
	cases := []struct {
		name, src, element, reason string
	}{
		{"capacity", cappedOpen, "station q", "finite capacity"},
		{"priority", priorityOpen, "station q", "priority discipline"},
		{"multiple closed classes", twoClosed, "class b", "at most one closed class"},
		{"mixed open and closed", mixed, "class closed", "cannot mix open and closed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mustResolve(t, tc.src, nil)
			refs := (Bounds{}).Check(r)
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
