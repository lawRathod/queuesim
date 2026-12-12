package validation

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
	"github.com/lawRathod/queuesim/spec/analyze"
)

// suiteConfidence is deliberately high: every case compares exact backends
// with the simulator, and the suite makes hundreds of such comparisons, so at
// 0.95 about one in twenty would miss by chance.
const suiteConfidence = 0.999

// suiteCase is one spec file and the options its backends share.
type suiteCase struct {
	name            string
	seed            int64
	replications    int
	horizon, warmup float64
	truncation      int
	// backends is the exact list of backends that must solve the case, in
	// analyze.Backends order. A backend that starts refusing changes it.
	backends []string
	// comparisons is the exact number of measure pairs analyze.Compare
	// cross-checks, including the theory result where a case has one.
	comparisons int
	// theory, when set, adds a closed-form exact result to the comparison.
	theory func(*spec.Resolved) *spec.Result
}

func TestSpecSuite(t *testing.T) {
	cases := []suiteCase{
		{
			name: "mm1-rho05", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000, truncation: 40,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 27,
		},
		{
			name: "mm1-rho08", seed: 2026, replications: 30,
			horizon: 1_000_000, warmup: 100_000, truncation: 100,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 27,
		},
		{
			name: "mmc-erlangc", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000, truncation: 100,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 27,
		},
		{
			name: "md1", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000,
			backends: []string{"bounds", "simulate"}, comparisons: 7,
			theory: md1Theory,
		},
		{
			name: "jackson-tandem", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000, truncation: 80,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 42,
		},
		{
			name: "machine-repair", seed: 2026, replications: 40,
			horizon: 400_000, warmup: 100_000,
			backends: []string{"bounds", "mva", "ctmc", "simulate"}, comparisons: 33,
		},
		{
			name: "mm1-feedback", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000, truncation: 60,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 27,
		},
		{
			name: "web-tier", seed: 2026, replications: 30,
			horizon: 1_000_000, warmup: 100_000, truncation: 30,
			backends: []string{"bounds", "jackson", "ctmc", "simulate"}, comparisons: 57,
		},
		{
			// The CTMC represents two-class FCFS as an ordered queue whose
			// state count grows exponentially in the task cap. Any cap it can
			// solve truncates too coarsely for the 1e-6 exact comparison, so
			// it is left off; the Pollaczek-Khinchine result is the reference.
			name: "multiclass-mg1", seed: 2026, replications: 20,
			horizon: 1_000_000, warmup: 100_000,
			backends: []string{"bounds", "simulate"}, comparisons: 13,
			theory: multiclassTheory,
		},
		{
			name: "mg1-uniform", seed: 2026, replications: 30,
			horizon: 400_000, warmup: 40_000,
			backends: []string{"bounds", "simulate"}, comparisons: 7,
			theory: mg1UniformTheory,
		},
		{
			name: "mm1k", seed: 2026, replications: 30,
			horizon: 1_000_000, warmup: 100_000,
			backends: []string{"ctmc", "simulate"}, comparisons: 7,
		},
		{
			name: "mmc-loss", seed: 2026, replications: 20,
			horizon: 400_000, warmup: 40_000,
			backends: []string{"ctmc", "simulate"}, comparisons: 7,
		},
		{
			name: "central-server", seed: 2026, replications: 30,
			horizon: 1000, warmup: 100,
			backends: []string{"bounds", "mva", "ctmc", "simulate"}, comparisons: 57,
		},
		{
			name: "two-class-closed", seed: 2026, replications: 30,
			horizon: 200, warmup: 20,
			backends: []string{"mva", "ctmc", "simulate"}, comparisons: 54,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := spec.Load(filepath.Join("testdata", tc.name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			r, err := spec.Resolve(s, nil)
			if err != nil {
				t.Fatal(err)
			}
			rep := analyze.Run(r, analyze.Backends(), spec.Options{
				Seed:         tc.seed,
				Replications: tc.replications,
				Confidence:   suiteConfidence,
				Horizon:      tc.horizon,
				Warmup:       tc.warmup,
				Truncation:   tc.truncation,
			}, 0)

			if got := solvedBackends(rep); !slices.Equal(got, tc.backends) {
				t.Errorf("solved backends = %v, want %v\n%s", got, tc.backends, skipText(rep.Skipped))
			}

			results := append([]*spec.Result(nil), rep.Results...)
			if tc.theory != nil {
				results = append(results, tc.theory(r))
			}
			comparisons, flags := analyze.Compare(results, 0)
			if len(flags) > 0 {
				t.Errorf("%d cross-check flags, want 0:\n%s", len(flags), flagText(flags))
			}
			if comparisons != tc.comparisons {
				t.Errorf("comparisons = %d, want %d", comparisons, tc.comparisons)
			}
			t.Logf("%v, %d comparisons", tc.backends, comparisons)
		})
	}
}

func solvedBackends(rep *analyze.Report) []string {
	out := make([]string, 0, len(rep.Results))
	for _, res := range rep.Results {
		out = append(out, res.Backend)
	}
	return out
}

// skipText lists why each backend produced no result, so a changed backend
// list shows the refusal or error that caused it.
func skipText(skips []analyze.Skip) string {
	var b strings.Builder
	b.WriteString("skipped:")
	for _, s := range skips {
		if s.Err != nil {
			fmt.Fprintf(&b, "\n  %s: %v", s.Backend, s.Err)
			continue
		}
		for _, ref := range s.Refusals {
			fmt.Fprintf(&b, "\n  %s: %s: %s", s.Backend, ref.Element, ref.Reason)
		}
	}
	return b.String()
}

// flagText prints every flag with both backend answers, including the kind and
// the interval endpoints, so a failure is diagnosable without a rerun.
func flagText(flags []analyze.Flag) string {
	var b strings.Builder
	for i, f := range flags {
		if i > 0 {
			b.WriteByte('\n')
		}
		where := f.Station
		if where == "" {
			where = "network"
		}
		if f.Class != "" {
			where += "/" + f.Class
		}
		fmt.Fprintf(&b, "  %s %s: A=%s %s value=%g lo=%g hi=%g; B=%s %s value=%g lo=%g hi=%g",
			where, f.Measure,
			f.A.Backend, f.A.Kind, f.A.Value, f.A.Lo, f.A.Hi,
			f.B.Backend, f.B.Kind, f.B.Value, f.B.Lo, f.B.Hi)
	}
	return b.String()
}

// mg1Theory builds the exact FCFS M/G/1 values at the first station from the
// Pollaczek-Khinchine mean wait wq. A class-c task waits wq and then receives
// its own mean service, so W_c = wq + E[S_c]; Little's law gives L_c = lambda_c
// W_c. The network response time equals the station response time because the
// case has one station.
func mg1Theory(r *spec.Resolved, wq float64) *spec.Result {
	res := &spec.Result{Backend: "theory", Kind: spec.Exact}
	st := &r.Stations[0]
	exact := func(station, class, name string, v float64) {
		res.Measures = append(res.Measures, spec.Measure{
			Station: station, Class: class, Name: name, Value: v, Lo: v, Hi: v,
		})
	}
	for c := range r.Classes {
		class := &r.Classes[c]
		rate := class.Lambda * class.Visits[0]
		w := wq + st.Service[c].Mean
		exact(st.Name, class.Name, spec.QueueLen, rate*w)
		exact(st.Name, class.Name, spec.ResponseTime, w)
		exact("", class.Name, spec.ResponseTime, w)
	}
	return res
}

// md1Theory computes M/D/1 at rho = lambda*S. Deterministic service has
// E[S^2] = S^2, so Pollaczek-Khinchine gives
// Wq = lambda*S^2 / (2(1-rho)) = rho*S / (2(1-rho)).
func md1Theory(r *spec.Resolved) *spec.Result {
	lambda := r.Params["rate"]
	service := r.Params["service_ms"]
	rho := lambda * service
	wq := rho * service / (2 * (1 - rho))
	return mg1Theory(r, wq)
}

// mg1UniformTheory computes M/G/1 with uniform service on [min, max]. Its
// second moment is E[S^2] = (max-min)^2/12 + mean^2, and Pollaczek-Khinchine
// gives Wq = lambda*E[S^2] / (2(1-rho)).
func mg1UniformTheory(r *spec.Resolved) *spec.Result {
	lambda := r.Params["rate"]
	lo, hi := r.Params["min_ms"], r.Params["max_ms"]
	mean := (lo + hi) / 2
	rho := lambda * mean
	es2 := (hi-lo)*(hi-lo)/12 + mean*mean
	wq := lambda * es2 / (2 * (1 - rho))
	return mg1Theory(r, wq)
}

// multiclassTheory computes a two-class FCFS M/G/1 queue. An arbitrary
// arrival is class c with probability lambda_c/lambda, so the mixed second
// moment is E[S^2] = sum_c (lambda_c/lambda) E[S_c^2], with E[S_c^2] =
// 2*mean_c^2 for exponential service. Pollaczek-Khinchine gives
// Wq = lambda*E[S^2] / (2(1-rho)), and FCFS makes that wait the same for both
// classes.
func multiclassTheory(r *spec.Resolved) *spec.Result {
	lambda0, lambda1 := r.Params["rate0"], r.Params["rate1"]
	mean0, mean1 := r.Params["mean0"], r.Params["mean1"]
	lambda := lambda0 + lambda1
	rho := lambda0*mean0 + lambda1*mean1
	es2 := (lambda0/lambda)*2*mean0*mean0 + (lambda1/lambda)*2*mean1*mean1
	wq := lambda * es2 / (2 * (1 - rho))
	return mg1Theory(r, wq)
}
