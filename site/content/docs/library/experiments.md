---
title: Experiments and export
weight: 5
---

One run is one sample. [`experiment.Run`](https://pkg.go.dev/github.com/lawRathod/queuesim/experiment#Run) repeats a model from derived seeds and reports a t-based confidence interval for each metric.

## Warm-up

Delete the transient before you average. [`WarmupMean`](https://pkg.go.dev/github.com/lawRathod/queuesim/experiment#WarmupMean) keeps a running mean that ignores observations before a simulated time:

```go
wm := &experiment.WarmupMean{WarmupMs: 40_000}
b.AddHook(func(now core.SimTime) {
	wm.Observe(now.Int64(), float64(server.InputLen()))
})
// after Run:
meanQueueLen := wm.Mean()
```

An observation at exactly `WarmupMs` is retained. A zero or negative warm-up retains every observation. `Mean()` returns 0 when no observation was retained, and `N()` returns the retained count. A `WarmupMean` is not safe for concurrent use; each replication owns its own.

For task-level metrics, filter tasks whose `BornMs` or completion time is before the warm-up horizon. A running mean removes the initial transient; it does not shorten a long autocorrelated run.

## Replications

```go
res, err := experiment.Run(experiment.Config{
	RootSeed:     2026,
	Replications: 20,
	Parallel:     4,
	Parameters:   map[string]any{"model": "mm1", "rho": 0.8},
}, func(seed int64) (map[string]float64, error) {
	return runOne(seed) // build a fresh simulation and return its metrics
})
if err != nil {
	return err
}
for _, m := range res.Metrics {
	fmt.Printf("%s: %.3f [%.3f, %.3f]\n", m.Name, m.Mean, m.CILow, m.CIHigh)
}
```

- Every replication gets a seed derived from `RootSeed` and its index. The derivation is stable, so the seeds are reproducible across processes.
- `RunFunc` is called once per replication and may run concurrently when `Parallel > 1`. It must build a fresh simulation and must not share mutable state between calls.
- `Confidence` defaults to 0.95. The interval is a two-sided t interval over the per-replication means.
- `Result.Replications` keeps every seed and metric; `Result.Metrics` is sorted by name.
- Every replication must return the same finite metric names. A missing name, an extra name, NaN, or infinity is an error rather than a silent zero.

The configuration checks are part of the API:

```text
experiment: nil RunFunc
experiment: Replications must be > 0, got %d
experiment: Confidence must be in (0,1), got %v
```

Choose the horizon and replication count from the precision you need. Queueing metrics at high utilization are sensitive to the realized load, so add simulated time before you add replications if a single run is too short. [Confidence and precision](../../trust/confidence/) covers the trade-off.

## Export

[`Result.Export(dir)`](https://pkg.go.dev/github.com/lawRathod/queuesim/experiment#Result.Export) creates the directory and writes three files:

| File | Contents |
|---|---|
| `replications.csv` | `seed,<metric>...`, one row per replication, in seed order |
| `summary.csv` | `metric,mean,sd,ci_low,ci_high,n`, one row per metric |
| `manifest.json` | The reproducibility record |

The manifest holds `root_seed`, `seeds`, `replication_count`, `confidence`, `go_version`, and, when the build provides them, `module_path`, `module_version`, `vcs_revision`, `vcs_time`, and `vcs_modified`. The caller's `Parameters` are stored under `config`. That key is easy to miss: the Go field is `Parameters`, the JSON key is `config`.

```go
if err := res.Export("results/mm1"); err != nil {
	return err
}
```

Metric names and JSON keys are sorted, and floats use the shortest representation that round-trips. An export from the same seeds is stable. Archive `manifest.json` with the CSVs and the commit you ran: it records the seed, the Go version, and the VCS revision that produced the numbers.

The [determinism page](../../trust/determinism/) explains why the same seed and draw order reproduce a run. The [reference](../../reference/cli/) covers the command-line flags that override a spec's parameters.
