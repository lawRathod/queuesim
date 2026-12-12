package analyze

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/analytic"
	"github.com/lawRathod/queuesim/ctmc"
	"github.com/lawRathod/queuesim/spec"
)

func result(backend string, kind spec.Kind, ms ...spec.Measure) *spec.Result {
	return &spec.Result{Backend: backend, Kind: kind, Measures: ms}
}

func m(name string, v, lo, hi float64) spec.Measure {
	return spec.Measure{Station: "q", Class: "job", Name: name, Value: v, Lo: lo, Hi: hi}
}

func exactM(name string, v float64) spec.Measure { return m(name, v, v, v) }

func TestCompareRules(t *testing.T) {
	inf := math.Inf(1)
	cases := []struct {
		name    string
		a, b    *spec.Result
		flagged bool
	}{
		{"exact pair within tolerance", result("x", spec.Exact, exactM("queue_len", 4)), result("y", spec.Exact, exactM("queue_len", 4+2e-6)), false},
		{"exact pair outside tolerance", result("x", spec.Exact, exactM("queue_len", 4)), result("y", spec.Exact, exactM("queue_len", 4.001)), true},
		{"exact inside bound", result("x", spec.Exact, exactM("response_time", 185.6)), result("b", spec.Bound, m("response_time", 156.7, 156.7, inf)), false},
		{"exact below bound", result("x", spec.Exact, exactM("response_time", 150)), result("b", spec.Bound, m("response_time", 156.7, 156.7, inf)), true},
		{"exact above bound, bound listed first", result("b", spec.Bound, m("throughput", 1, 1, 2)), result("x", spec.Exact, exactM("throughput", 2.1)), true},
		// A CI gets no tolerance: 4 is 2e-6 below [4.000002, 5], inside the
		// 4e-6 an exact comparison would allow.
		{"exact just outside CI", result("x", spec.Exact, exactM("queue_len", 4)), result("s", spec.Estimate, m("queue_len", 4.5, 4.000002, 5)), true},
		{"exact inside CI", result("x", spec.Exact, exactM("queue_len", 4)), result("s", spec.Estimate, m("queue_len", 4.1, 3.9, 4.3)), false},
		{"CI overlapping bound", result("b", spec.Bound, m("throughput", 1, 1, 2)), result("s", spec.Estimate, m("throughput", 2.05, 1.95, 2.15)), false},
		{"CI clear of bound", result("s", spec.Estimate, m("throughput", 2.5, 2.4, 2.6)), result("b", spec.Bound, m("throughput", 1, 1, 2)), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, flags := Compare([]*spec.Result{tc.a, tc.b}, 0)
			if n != 1 {
				t.Fatalf("compared %d pairs, want 1", n)
			}
			if got := len(flags) == 1; got != tc.flagged {
				t.Fatalf("flags = %+v, want flagged %v", flags, tc.flagged)
			}
		})
	}
}

func TestCompareSkipsUncoveredPairs(t *testing.T) {
	// Two estimates are never compared, and measures only one result
	// reports are not compared either.
	a := result("s1", spec.Estimate, m("queue_len", 1, 0.9, 1.1))
	b := result("s2", spec.Estimate, m("queue_len", 9, 8.9, 9.1))
	c := result("x", spec.Exact, exactM("blocking", 0.1))
	if n, flags := Compare([]*spec.Result{a, b, c}, 0); n != 0 || len(flags) != 0 {
		t.Fatalf("Compare = %d, %+v; want no comparisons", n, flags)
	}
}

func TestRunWebTier(t *testing.T) {
	f, err := os.Open("../../examples/specs/web-tier.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := spec.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	r, err := spec.Resolve(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := Run(r, []spec.Backend{analytic.Bounds{}, analytic.Jackson{}, analytic.MVA{}, ctmc.Backend{}}, spec.Options{Truncation: 25}, 0)
	var got []string
	for _, res := range rep.Results {
		got = append(got, res.Backend)
	}
	if strings.Join(got, ",") != "bounds,jackson,ctmc" {
		t.Errorf("solved by %v, want bounds, jackson and ctmc", got)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0].Backend != "mva" || len(rep.Skipped[0].Refusals) == 0 {
		t.Errorf("skipped = %+v, want mva refused", rep.Skipped)
	}
	// 3 utilizations and 2 network measures against the bounds for each of
	// the two exact backends, plus all 14 measures between them.
	if rep.Comparisons != 24 || len(rep.Flags) != 0 {
		t.Errorf("comparisons = %d, flags = %+v; want 24 and none", rep.Comparisons, rep.Flags)
	}
}
