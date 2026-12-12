// Package experiment turns a deterministic model into evidence: it runs N
// independent replications from seeds derived from one root seed and reports
// per-metric means with t-based confidence intervals and reproducible
// exports.
//
// The package is model-agnostic. The caller supplies a RunFunc that builds
// and runs one replication from a seed and returns its metrics:
//
//	res, err := experiment.Run(experiment.Config{
//		RootSeed:     2026,
//		Replications: 20,
//		Parallel:     4,
//		Parameters:   map[string]any{"rho": 0.8, "service_ms": 100},
//	}, func(seed int64) (map[string]float64, error) {
//		return runOneMM1(seed) // a fresh simulation per call
//	})
//	if err != nil { ... }
//	if err := res.Export("out"); err != nil { ... }
//
// # Seeds and determinism
//
// Seeds(root, n) derives replication i (0-based) with
// core.DeriveSubstreamSeed(uint64(root), "experiment.replication.<i>") and
// converts the result to int64 (a bit-preserving conversion, so derived
// seeds may be negative). The derivation is a pure, stable function: it
// consumes no randomness and never consults the clock. Run records the seeds
// in Result and in every export.
//
// A RunFunc must construct its own simulation and engine state on each call.
// It is called from multiple goroutines when Config.Parallel > 1, so it must
// not share mutable state between calls. Because each replication owns its
// simulation, a parallel run returns the same per-replication results, in the
// same seed order, as a sequential run; exports are byte-identical.
//
// # Warm-up
//
// Deleting warm-up observations is the model's job, because only the model
// sees task timestamps and can decide which tasks were born before the
// system reached steady state. The pattern is to keep a WarmupMean in the
// per-tick hook, feed it the simulated time and the sampled value, and return
// its Mean() as the replication metric:
//
//	wm := &experiment.WarmupMean{WarmupMs: 20_000}
//	b.AddHook(func(now core.SimTime) {
//		wm.Observe(now.Int64(), float64(processor.InputLen()))
//	})
//	// ... run ...
//	metrics["mean_queue_len"] = wm.Mean()
//
// For task-level metrics, filter tasks whose BornMs is before the warm-up
// horizon before computing latencies. A running mean is not a substitute for
// a longer run when the remaining series is autocorrelated; it only removes
// the initial transient.
//
// # Exports
//
// Export writes three files into a directory:
//
//	replications.csv  seed,<metric>...   one row per replication
//	summary.csv       metric,mean,sd,ci_low,ci_high,n
//	manifest.json     root seed, seeds, replication count, Go version,
//	                  module version / VCS revision, and caller parameters
//
// Metric names are sorted in Result, both CSVs, and every JSON key, so map
// iteration never determines output order. Floats use the shortest
// round-tripping representation.
package experiment

import (
	"fmt"
	"math"
	"sort"
	"sync"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/observe"
)

// RunFunc runs one replication and returns its metrics. Each call receives a
// distinct derived seed and must build a fresh model and simulation. It may
// be called concurrently when Config.Parallel > 1.
type RunFunc func(seed int64) (map[string]float64, error)

// Config controls one experiment.
type Config struct {
	// RootSeed is the seed from which every replication seed is derived.
	RootSeed int64
	// Replications is the number of independent runs (N) and must be > 0.
	Replications int
	// Parallel is the number of replications to run concurrently. 0 and 1
	// run sequentially; values above Replications are clamped. Results are
	// identical for any setting because each replication is independent.
	Parallel int
	// Confidence is the two-sided confidence level for the mean interval,
	// in (0,1). 0 defaults to 0.95.
	Confidence float64
	// Parameters is caller-supplied configuration copied into Result and
	// manifest.json. Values must be JSON-marshalable.
	Parameters map[string]any
}

// Replication is one run's seed and metrics.
type Replication struct {
	Seed    int64
	Metrics map[string]float64
}

// MetricSummary is the across-replication summary of one metric.
type MetricSummary struct {
	Name   string
	Mean   float64 // sample mean
	SD     float64 // sample standard deviation (n-1 denominator)
	CILow  float64 // two-sided Confidence interval for the mean
	CIHigh float64
	Min    float64
	Max    float64
	N      int
}

// Result is a completed experiment. Replications are in seed order and
// Metrics are sorted by name, independent of map iteration order.
type Result struct {
	RootSeed     int64
	Seeds        []int64
	Confidence   float64
	Parameters   map[string]any
	Replications []Replication
	Metrics      []MetricSummary
}

// Seeds derives n replication seeds from rootSeed. Replication i uses
// "experiment.replication.<i>" as its substream name, so the mapping is
// stable across processes and releases.
func Seeds(rootSeed int64, n int) []int64 {
	if n < 0 {
		panic("experiment: negative replication count")
	}
	seeds := make([]int64, n)
	for i := range seeds {
		name := "experiment.replication." + fmt.Sprint(i)
		seeds[i] = int64(core.DeriveSubstreamSeed(uint64(rootSeed), name))
	}
	return seeds
}

// Run executes cfg.Replications independent runs and summarizes their
// metrics. It returns the first replication error (reported with its index
// and seed) and no partial Result.
//
// Every replication must return the same set of metric names with finite
// values; a missing or extra name, NaN, or infinity is an error rather than a
// silently inconsistent CSV. Metric order is sorted by name.
func Run(cfg Config, run RunFunc) (*Result, error) {
	if run == nil {
		return nil, fmt.Errorf("experiment: nil RunFunc")
	}
	if cfg.Replications <= 0 {
		return nil, fmt.Errorf("experiment: Replications must be > 0, got %d", cfg.Replications)
	}
	if cfg.Parallel < 0 {
		return nil, fmt.Errorf("experiment: Parallel must be >= 0, got %d", cfg.Parallel)
	}
	confidence := cfg.Confidence
	if confidence == 0 {
		confidence = 0.95
	}
	if !(confidence > 0 && confidence < 1) {
		return nil, fmt.Errorf("experiment: Confidence must be in (0,1), got %v", cfg.Confidence)
	}

	seeds := Seeds(cfg.RootSeed, cfg.Replications)
	reps := make([]Replication, len(seeds))
	errs := make([]error, len(seeds))
	runOne := func(i int) {
		metrics, err := run(seeds[i])
		if err != nil {
			errs[i] = err
			return
		}
		reps[i] = Replication{Seed: seeds[i], Metrics: metrics}
	}

	if cfg.Parallel <= 1 || len(seeds) == 1 {
		for i := range seeds {
			runOne(i)
		}
	} else {
		workers := cfg.Parallel
		if workers > len(seeds) {
			workers = len(seeds)
		}
		jobs := make(chan int)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range jobs {
					runOne(i)
				}
			}()
		}
		for i := range seeds {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("experiment: replication %d (seed %d): %w", i, seeds[i], err)
		}
	}

	names, err := validateMetrics(reps)
	if err != nil {
		return nil, err
	}
	summaries := make([]MetricSummary, 0, len(names))
	for _, name := range names {
		st := observe.NewStats()
		for _, rep := range reps {
			st.Push(rep.Metrics[name])
		}
		lo, hi := st.ConfidenceInterval(1 - confidence)
		summaries = append(summaries, MetricSummary{
			Name:   name,
			Mean:   st.Mean(),
			SD:     st.StdDev(),
			CILow:  lo,
			CIHigh: hi,
			Min:    st.Min(),
			Max:    st.Max(),
			N:      int(st.N()),
		})
	}

	return &Result{
		RootSeed:     cfg.RootSeed,
		Seeds:        seeds,
		Confidence:   confidence,
		Parameters:   cloneParams(cfg.Parameters),
		Replications: reps,
		Metrics:      summaries,
	}, nil
}

// validateMetrics checks that every replication returned exactly the same
// finite metric names as the first, then returns those names sorted.
func validateMetrics(reps []Replication) ([]string, error) {
	first := reps[0]
	names := make([]string, 0, len(first.Metrics))
	for name := range first.Metrics {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if v := first.Metrics[name]; math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("experiment: replication 0 (seed %d) metric %q is not finite: %v", first.Seed, name, v)
		}
	}
	for i := 1; i < len(reps); i++ {
		rep := reps[i]
		if len(rep.Metrics) != len(first.Metrics) {
			return nil, fmt.Errorf("experiment: replication %d (seed %d) returned %d metrics; replication 0 returned %d", i, rep.Seed, len(rep.Metrics), len(first.Metrics))
		}
		for _, name := range names {
			v, ok := rep.Metrics[name]
			if !ok {
				return nil, fmt.Errorf("experiment: replication %d (seed %d) is missing metric %q", i, rep.Seed, name)
			}
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("experiment: replication %d (seed %d) metric %q is not finite: %v", i, rep.Seed, name, v)
			}
		}
	}
	return names, nil
}

func cloneParams(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
