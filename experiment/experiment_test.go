package experiment_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
)

func TestSeedsStable(t *testing.T) {
	// Golden values freeze the derivation: a future change to the
	// derivation must be a deliberate, documented migration, because old
	// seeds are the difference between a reproducible run and a new one.
	want := []int64{
		-6486013209752856482,
		-6486012110241228271,
		-6486015408776112904,
		-6486014309264484693,
		-6486008811706343638,
	}
	got := experiment.Seeds(42, 5)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Seeds(42, 5) = %v, want %v", got, want)
	}
	if again := experiment.Seeds(42, 5); !reflect.DeepEqual(again, got) {
		t.Fatalf("seed derivation not repeatable: %v then %v", got, again)
	}
	if other := experiment.Seeds(43, 5); reflect.DeepEqual(other, got) {
		t.Fatal("different root seeds produced the same replication seeds")
	}
	if n := len(experiment.Seeds(42, 0)); n != 0 {
		t.Fatalf("Seeds(_, 0) has length %d", n)
	}
}

func TestRunSummaryKnownSamples(t *testing.T) {
	const n = 20
	seeds := experiment.Seeds(99, n)
	values := make(map[int64]float64, n)
	for i, seed := range seeds {
		values[seed] = float64(i + 1)
	}
	res, err := experiment.Run(experiment.Config{RootSeed: 99, Replications: n}, func(seed int64) (map[string]float64, error) {
		return map[string]float64{"x": values[seed]}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Seeds, seeds) {
		t.Fatalf("Result.Seeds = %v, want %v", res.Seeds, seeds)
	}
	if res.Confidence != 0.95 {
		t.Fatalf("default confidence = %v, want 0.95", res.Confidence)
	}
	if len(res.Metrics) != 1 {
		t.Fatalf("got %d metric summaries, want 1", len(res.Metrics))
	}
	m := res.Metrics[0]
	if m.Name != "x" || m.N != n {
		t.Fatalf("summary = %+v, want name x and n %d", m, n)
	}
	if math.Abs(m.Mean-10.5) > 1e-12 {
		t.Errorf("mean = %v, want 10.5", m.Mean)
	}
	wantSD := math.Sqrt(35) // sample sd of 1..20
	if math.Abs(m.SD-wantSD) > 1e-12 {
		t.Errorf("sample sd = %v, want %v", m.SD, wantSD)
	}
	if m.Min != 1 || m.Max != 20 {
		t.Errorf("min/max = %v/%v, want 1/20", m.Min, m.Max)
	}
	// Exact two-sided 95% t critical value for df=19.
	const t19 = 2.093024054408263
	wantHalf := t19 * wantSD / math.Sqrt(n)
	gotHalf := (m.CIHigh - m.CILow) / 2
	if math.Abs(gotHalf-wantHalf)/wantHalf > 0.005 {
		t.Errorf("CI half-width = %v, want %v (t-based, +/-0.5%%)", gotHalf, wantHalf)
	}
	if math.Abs(m.CILow-(m.Mean-wantHalf))/(wantHalf) > 0.005 || math.Abs(m.CIHigh-(m.Mean+wantHalf))/(wantHalf) > 0.005 {
		t.Errorf("CI = [%v, %v], want about [%v, %v]", m.CILow, m.CIHigh, m.Mean-wantHalf, m.Mean+wantHalf)
	}
}

// TestConfidenceIntervalCoverage runs many small experiments over known
// i.i.d. uniform samples and checks that the 95% interval for the mean
// contains the true mean about 95% of the time. Seeds are fixed, so this is
// deterministic; a CI that is too narrow or too wide fails.
func TestConfidenceIntervalCoverage(t *testing.T) {
	const (
		experiments  = 200
		replications = 30
		trueMean     = 0.5
	)
	covered := 0
	for root := int64(0); root < experiments; root++ {
		res, err := experiment.Run(experiment.Config{RootSeed: root, Replications: replications}, func(seed int64) (map[string]float64, error) {
			u := core.NewSubstreamRNG(uint64(seed), "coverage").Float64()
			return map[string]float64{"u": u}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		m := res.Metrics[0]
		if m.CILow <= trueMean && trueMean <= m.CIHigh {
			covered++
		}
	}
	coverage := float64(covered) / experiments
	if coverage < 0.90 || coverage > 0.99 {
		t.Fatalf("95%% CI covered the true mean in %.1f%% of %d experiments, want about 95%%", coverage*100, experiments)
	}
}

func TestMetricOrderAndCSVs(t *testing.T) {
	// Insert keys in different orders per replication; output must still be
	// alphabetical.
	orders := [][]string{
		{"zeta", "alpha", "middle"},
		{"middle", "zeta", "alpha"},
		{"alpha", "middle", "zeta"},
	}
	res, err := experiment.Run(experiment.Config{RootSeed: 5, Replications: 3}, func(seed int64) (map[string]float64, error) {
		idx := -1
		for i, s := range experiment.Seeds(5, 3) {
			if s == seed {
				idx = i
			}
		}
		out := map[string]float64{}
		for j, name := range orders[idx] {
			out[name] = float64(j + idx)
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range res.Metrics {
		names = append(names, m.Name)
	}
	if want := []string{"alpha", "middle", "zeta"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("summary order = %v, want %v", names, want)
	}

	var repCSV bytes.Buffer
	if err := res.WriteReplicationsCSV(&repCSV); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, repCSV.String())
	if want := []string{"seed", "alpha", "middle", "zeta"}; !reflect.DeepEqual(rows[0], want) {
		t.Fatalf("replication header = %v, want %v", rows[0], want)
	}
	if len(rows) != 4 {
		t.Fatalf("replication CSV has %d rows, want 4", len(rows))
	}

	var summaryCSV bytes.Buffer
	if err := res.WriteSummaryCSV(&summaryCSV); err != nil {
		t.Fatal(err)
	}
	srows := readCSV(t, summaryCSV.String())
	if want := []string{"metric", "mean", "sd", "ci_low", "ci_high", "n"}; !reflect.DeepEqual(srows[0], want) {
		t.Fatalf("summary header = %v, want %v", srows[0], want)
	}
	for i, want := range []string{"alpha", "middle", "zeta"} {
		if got := srows[i+1][0]; got != want {
			t.Fatalf("summary row %d metric = %q, want %q", i, got, want)
		}
	}
}

func TestParallelMatchesSequential(t *testing.T) {
	cfg := experiment.Config{
		RootSeed:     77,
		Replications: 40,
		Parameters:   map[string]any{"rho": 0.8, "model": "parallel-check", "flag": true},
	}
	run := func(seed int64) (map[string]float64, error) {
		u := core.NewSubstreamRNG(uint64(seed), "parallel-check")
		x := u.Float64()
		return map[string]float64{
			"alpha":   x,
			"beta":    x * x,
			"gamma":   math.Sin(x),
			"delta":   float64(uint64(seed) % 97),
			"epsilon": -x,
		}, nil
	}

	seq, err := experiment.Run(experiment.Config{
		RootSeed: cfg.RootSeed, Replications: cfg.Replications, Parallel: 1, Parameters: cfg.Parameters,
	}, run)
	if err != nil {
		t.Fatal(err)
	}
	par, err := experiment.Run(experiment.Config{
		RootSeed: cfg.RootSeed, Replications: cfg.Replications, Parallel: 8, Parameters: cfg.Parameters,
	}, run)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seq, par) {
		t.Fatal("sequential and parallel Results differ")
	}

	for _, tc := range []struct {
		name  string
		write func(*experiment.Result, *bytes.Buffer) error
	}{
		{"replications", func(r *experiment.Result, b *bytes.Buffer) error { return r.WriteReplicationsCSV(b) }},
		{"summary", func(r *experiment.Result, b *bytes.Buffer) error { return r.WriteSummaryCSV(b) }},
		{"manifest", func(r *experiment.Result, b *bytes.Buffer) error { return r.WriteManifest(b) }},
	} {
		var seqOut, parOut bytes.Buffer
		if err := tc.write(seq, &seqOut); err != nil {
			t.Fatal(err)
		}
		if err := tc.write(par, &parOut); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(seqOut.Bytes(), parOut.Bytes()) {
			t.Fatalf("%s export differs between sequential and parallel runs:\n--- sequential ---\n%s\n--- parallel ---\n%s", tc.name, seqOut.String(), parOut.String())
		}
	}
}

func TestParallelRunsConcurrently(t *testing.T) {
	const reps = 4
	started := make(chan struct{}, reps)
	release := make(chan struct{})
	var active, maxActive int32
	done := make(chan error, 1)
	go func() {
		_, err := experiment.Run(experiment.Config{RootSeed: 9, Replications: reps, Parallel: reps}, func(seed int64) (map[string]float64, error) {
			cur := atomic.AddInt32(&active, 1)
			for {
				old := atomic.LoadInt32(&maxActive)
				if cur <= old || atomic.CompareAndSwapInt32(&maxActive, old, cur) {
					break
				}
			}
			started <- struct{}{}
			select {
			case <-release:
			case <-time.After(2 * time.Second):
			}
			atomic.AddInt32(&active, -1)
			return map[string]float64{"x": float64(uint64(seed) % 11)}, nil
		})
		done <- err
	}()

	// Two replications must be in flight at once, or Parallel is not
	// actually running goroutines.
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("second parallel replication did not start")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&maxActive); got < 2 {
		t.Fatalf("max concurrent replications = %d, want at least 2", got)
	}
}

func TestExport(t *testing.T) {
	params := map[string]any{"rho": 0.8, "service_ms": 100, "model": "mm1"}
	res, err := experiment.Run(experiment.Config{
		RootSeed: 2026, Replications: 4, Confidence: 0.95, Parameters: params,
	}, func(seed int64) (map[string]float64, error) {
		x := core.NewSubstreamRNG(uint64(seed), "export").Float64()
		return map[string]float64{"mean_queue_len": 3.2 + x/100, "throughput": 0.8 - x/1000}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := res.Export(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"replications.csv", "summary.csv", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}

	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest experiment.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if manifest.RootSeed != 2026 || manifest.ReplicationCount != 4 || manifest.Confidence != 0.95 {
		t.Errorf("manifest header = %+v", manifest)
	}
	if !reflect.DeepEqual(manifest.Seeds, res.Seeds) {
		t.Errorf("manifest seeds = %v, want %v", manifest.Seeds, res.Seeds)
	}
	if manifest.GoVersion == "" {
		t.Error("manifest has no go_version")
	}
	if manifest.ModulePath == "" && manifest.ModuleVersion == "" && manifest.VCSRevision == "" {
		t.Error("manifest has no module version or VCS revision")
	}
	if manifest.Parameters["model"] != "mm1" || manifest.Parameters["rho"] != 0.8 {
		t.Errorf("manifest config = %v", manifest.Parameters)
	}
	if !strings.Contains(string(raw), `"config"`) {
		t.Error("manifest lacks config object")
	}

	repCSV, err := os.ReadFile(filepath.Join(dir, "replications.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, string(repCSV))
	if len(rows) != 5 {
		t.Fatalf("replications.csv has %d rows, want 5", len(rows))
	}
	if want := []string{"seed", "mean_queue_len", "throughput"}; !reflect.DeepEqual(rows[0], want) {
		t.Fatalf("replications.csv header = %v, want %v", rows[0], want)
	}
}

func TestRunErrors(t *testing.T) {
	ok := func(int64) (map[string]float64, error) { return map[string]float64{"x": 1}, nil }
	cases := []struct {
		name string
		cfg  experiment.Config
		run  experiment.RunFunc
		want string
	}{
		{"nil run", experiment.Config{Replications: 1}, nil, "nil RunFunc"},
		{"zero replications", experiment.Config{Replications: 0}, ok, "Replications"},
		{"bad confidence", experiment.Config{Replications: 1, Confidence: 1}, ok, "Confidence"},
		{"negative parallel", experiment.Config{Replications: 1, Parallel: -1}, ok, "Parallel"},
		{"run error", experiment.Config{Replications: 2}, func(seed int64) (map[string]float64, error) {
			if seed == experiment.Seeds(0, 2)[0] {
				return nil, os.ErrClosed
			}
			return map[string]float64{"x": 1}, nil
		}, "replication 0"},
		{"inconsistent metrics", experiment.Config{Replications: 2}, func(seed int64) (map[string]float64, error) {
			if seed == experiment.Seeds(0, 2)[0] {
				return map[string]float64{"x": 1}, nil
			}
			return map[string]float64{"y": 2}, nil
		}, "missing metric"},
		{"non-finite metric", experiment.Config{Replications: 1}, func(int64) (map[string]float64, error) {
			return map[string]float64{"x": math.NaN()}, nil
		}, "not finite"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := experiment.Run(tc.cfg, tc.run)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestWarmupMean(t *testing.T) {
	wm := &experiment.WarmupMean{WarmupMs: 100}
	wm.Observe(0, 1000)
	wm.Observe(99, 1000)
	wm.Observe(100, 2)
	wm.Observe(200, 4)
	if got := wm.N(); got != 2 {
		t.Fatalf("N = %d, want 2", got)
	}
	if got := wm.Mean(); got != 3 {
		t.Fatalf("Mean = %v, want 3", got)
	}
	if empty := (&experiment.WarmupMean{WarmupMs: 10}); empty.Mean() != 0 || empty.N() != 0 {
		t.Fatalf("empty warm-up mean = %v/%d, want 0/0", empty.Mean(), empty.N())
	}
}

func readCSV(t *testing.T, in string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(in)).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v\n%s", err, in)
	}
	return rows
}
