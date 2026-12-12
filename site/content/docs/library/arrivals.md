---
title: Arrivals
weight: 1
---

An arrival source injects tasks into one queue at simulated times. Use [`NewPoissonSource`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#NewPoissonSource) for a rate, [`NewRenewalSource`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#NewRenewalSource) for any distribution of gaps, or [`NewReplaySource`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#NewReplaySource) for a fixed trace.

Every source takes an [`ArrivalConfig`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#ArrivalConfig): the destination queue, the inclusive horizon `EndMs`, a `Name`, an optional `FirstID`, and an optional `Class`. The source stamps each task with a consecutive `ID`, `Attempt: 1`, the configured `Class`, and its scheduled arrival time in `BornMs`.

## Poisson arrivals

Pass the rate per simulated millisecond. Eight arrivals per second is `0.008`.

```go
src := model.NewPoissonSource(sim, model.ArrivalConfig{
	Queue: waiting,
	EndMs: 400_000,
	Name:  "mm1.arrivals",
}, 0.008) // 8 per simulated second
src.Start()
```

`Name` is required and names the deterministic substream `model.arrival.<Name>`, so give each stochastic source a distinct name. A task arriving exactly at `EndMs` is injected. `Start` must be called once before the topology runs; a second call panics with `model: ArrivalSource.Start called more than once`.

`Count` returns the number of tasks the queue accepted. Tasks rejected by a finite-capacity queue are not counted, but they still consumed their place in the arrival process.

## Renewal arrivals

A renewal source accepts any value whose `Sample()` returns a `float64`. Samples are interpreted as simulated milliseconds. Build the distribution on a named substream so its draws follow the simulation seed:

```go
gap := dists.NewWeibull(2.0, 50.0, sim.Substream("weibull.gap"))
src := model.NewRenewalSource(sim, model.ArrivalConfig{
	Queue: waiting,
	EndMs: 400_000,
	Name:  "weibull.arrivals",
}, gap)
src.Start()
```

`Name` is still required, but the distribution owns its `Source`; the name does not select the distribution's substream. Samples must be finite and strictly positive. A non-positive, NaN, or infinite draw panics with `model: renewal inter-arrival sample must be finite and > 0`.

`dists.NewExponential` takes its own seed instead of a `Source`, so it is not tied to the simulation seed. Use `NewPoissonSource` for exponential gaps.

## Replay arrivals

A replay source injects one task at each time in a slice. It copies and sorts the slice, injects multiple tasks at duplicate times, ignores times after `EndMs`, and rejects negative times:

```go
src := model.NewReplaySource(sim, model.ArrivalConfig{
	Queue: waiting,
	EndMs: 400_000,
	Name:  "replay",
}, []int64{0, 10, 10, 250, 1000})
src.Start()
```

A negative time panics with `model: replay arrival times must be non-negative`. Replay uses no randomness, and `Name` has no effect on the draws. All replay events are scheduled when `Start` runs, so memory grows with the length of the trace.

## Time resolution

Simulated time is whole milliseconds, but Poisson and renewal gaps are real valued. The source keeps a fractional carry: it adds each sampled gap to the carry, schedules the next arrival at the whole-millisecond part, and keeps the remainder. Rounding therefore does not accumulate, and the long-run arrival rate follows the sampled distribution even when the mean gap is below one millisecond.

Two arrivals can still share a millisecond when the carry does not cross an integer. The source injects them in draw order. If the timing of individual arrivals matters, keep the mean gap well above the 1 ms grid; the M/M/1 example uses a 125 ms mean gap at eight arrivals per second.

For several sources feeding one queue, give each a distinct `Name` and `FirstID` so their random streams and task IDs do not collide. Set `Class` on the source to route or serve its tasks by class.
