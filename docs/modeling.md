# Modeling queues with queuesim

This is the runnable cookbook for the public modeling library. It covers the
same ground as the four programs in [`examples/`](../examples/):

| Example | What it builds | Closed form |
|---|---|---|
| [`examples/mm1`](../examples/mm1/README.md) | One server, Poisson arrivals, exponential service | M/M/1 |
| [`examples/mmc`](../examples/mmc/README.md) | c servers sharing one waiting line | Erlang C |
| [`examples/tandem`](../examples/tandem/README.md) | Two single-server stages in series | Jackson tandem |
| [`examples/machine-repair`](../examples/machine-repair/README.md) | N machines, c repairers, closed loop | M/M/c//N birth-death |

Each example runs independent replications through
[`experiment`](../experiment/experiment.go) and prints the analytic value next
to the replication confidence interval. The
[`validation`](../validation/doc.go) package turns the same comparisons into
tests, including Little's law.

```bash
go run ./examples/mm1
go run ./examples/mmc
go run ./examples/tandem
go run ./examples/machine-repair
go test -v ./validation
```

## The shape of a model

A model is a `core.Simulation` plus a `model.TopologyBuilder`. The builder
owns queues, processors, workers, and the pump. The pump runs every simulated
millisecond (configurable with `SetPump`), drains each queue into the
processors it feeds, ticks each processor, then calls the hooks. A `Task`
carries `ID`, `Attempt`, `Class`, and `BornMs` (the scheduled arrival time).

```go
sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
if err != nil {
    return err
}
b := model.NewTopologyBuilder(sim)
b.AddQueue("waiting", 0)             // 0 = unbounded
b.AddProcessor(model.ProcessorConfig{
    Name:        "server",
    Budget:      1,
    ServiceRate: 1.0 / 100.0,        // per simulated ms
    ServiceSrc:  sim.Substream("mm1.service"),
})
b.Feed(b.Queue("waiting"), b.Processor("server"))
b.SetEnd(400_000)                    // 400 simulated seconds
topo, err := b.Build()
if err != nil {
    return err
}
topo.Run()
```

`SetEnd` is the pump horizon. Events already scheduled at the horizon still
fire after the pump stops, so completions in the tail are not lost. The
`System` authoring surface (see [`model/README.md`](../model/README.md)) wraps
this pattern with named services and automatic monitoring. The examples use
the builder directly because they need only one or two stages.

## Arrivals

`model.ArrivalSource` injects tasks into one queue. Construct it, call
`Start()` once, then run the topology. It sets each task's `ID`
(consecutive from `FirstID`), `Attempt = 1`, and `BornMs` to the scheduled
arrival time.

### Poisson

```go
src := model.NewPoissonSource(sim, model.ArrivalConfig{
    Queue: waiting,
    EndMs: 400_000,
    Name:  "mm1.arrivals",
}, 0.008) // rate per simulated millisecond (8 per second)
src.Start()
```

The rate is per millisecond. Divide a per-second rate by 1000. `Name` names
the deterministic substream (`model.arrival.<Name>`), so give each stochastic
source a distinct name. A task arriving exactly at `EndMs` is injected.

### Renewal

Use any distribution whose `Sample()` returns a positive `float64`. The
distribution must draw from a source tied to this simulation, normally
`sim.Substream("...")`:

```go
svcDist := dists.NewWeibull(2.0, 50.0, sim.Substream("weibull.gap"))
src := model.NewRenewalSource(sim, model.ArrivalConfig{
    Queue: waiting,
    EndMs: 400_000,
    Name:  "weibull.arrivals",
}, svcDist)
src.Start()
```

`dists.NewExponential` takes its own seed rather than a `Source`, so it is not
tied to the simulation seed. Use `NewPoissonSource` for exponential gaps
unless you deliberately want a separately seeded stream.

### Replay

`NewReplaySource` injects one task at each time in the slice, copies and sorts
it, and injects multiple tasks at duplicate times. Times after `EndMs` are
truncated; negative times panic.

```go
src := model.NewReplaySource(sim, model.ArrivalConfig{
    Queue: waiting,
    EndMs: 400_000,
    Name:  "replay",
}, []int64{0, 10, 10, 250, 1000})
src.Start()
```

### Time resolution

Simulated time is whole milliseconds. Poisson and renewal gaps are real
valued: the source keeps a fractional carry and schedules the next arrival at
the floor of the accumulated gap. Rounding therefore does not accumulate
drift. Keep the mean gap at 10 ms or more. Below that, the 1 ms grid is a
visible fraction of the interarrival time and the realized process is no
longer a good approximation of the continuous one.

## Service distributions

`ProcessorConfig` accepts two service models:

- `ServiceMs` is a fixed service time. This is the M/D/1 case.
- `ServiceRate` (per simulated millisecond) with a `ServiceSrc` samples an
  exponential service time. `ServiceRate` overrides `ServiceMs`.

`Budget` bounds concurrent service. `Budget: 1` is a single server;
`Budget: c` is an M/M/c server pool. Each processor is a queue, a worker, and
a queue: tasks wait in its input buffer, up to `Budget` are in service, and
completed tasks go to the output edges.

For service distributions other than fixed and exponential, use a small
custom component that schedules a completion with `sim.ScheduleIn`, or model
the stage with `core/process`. The built-in processor deliberately keeps the
two common cases. A deterministic sample from `dists` can be used for the
arrival side, but `ProcessorConfig` does not take a `Sample()` distribution.

### The whole-millisecond warning

An exponential service time is rounded to the nearest integer millisecond.
For an exponential distribution with mean `1/λ`, the rounded sample
has mean `1/λ + 0.5` ms. At a 10 ms mean that is 5%; at 100 ms it is
0.5%. This is why the examples and validation use a 100 ms mean service.

The rounding is not the only discrete effect. At high utilization, the 1 ms
pump granularity is amplified by queueing. The validation package uses a
moderate repair load for that reason; see [Validation](#validation) for the
measured high-load numbers.

### Completion observations

`Processor.OnComplete` runs once per completed service, before the task is
forwarded. It receives the task and the completion time. Use it for sojourn
latency:

```go
server.OnComplete(func(task model.Task, at core.SimTime) {
    sojourn := at.Int64() - task.BornMs
    // accumulate after the warm-up horizon
})
```

The hook must be read-only. It runs on the simulation path, so it may not
schedule events, draw RNG, or mutate the simulation.

## Routing

`Feed(q, p)` wires a queue to a processor. `Connect(p, q, net)` wires a
processor to a downstream queue, optionally through a `Network` (delay,
jitter, loss). `Connect(p, q, nil)` is a direct zero-cost edge.

**A Processor sends each completed task to every registered output edge.**
Edges are fan-out, not a load balancer. This is the most important routing
detail to internalize:

```go
b.Connect(server, auditQueue, nil)
b.Connect(server, resultQueue, nil)
// Every completed task is added to BOTH auditQueue and resultQueue.
```

If you want one of several destinations, do not register several edges.
Route from a queue with a custom component, split the input into separate
processors, or use task classes and separate paths. For a tandem, each
processor has exactly one edge to the next queue. For a fan-out, multiple
edges are exactly what you want, but each edge duplicates the task's future
work.

A `Network` adds delay and loss to one edge:

```go
link := b.AddNetwork(model.NetworkConfig{
    Name:    "wan",
    DelayMs: 5,
    JitterMs: 2,
    DropRate: 0.01,
    LinkSrc: sim.Substream("wan.loss"),
}).Network("wan")
b.Connect(server, remoteQueue, link)
```

A dropped task is counted by the processor's `Dropped()` and does not reach
the destination.

## Metrics

There are two ways to observe a model.

### Automatic metrics with `System`

A `model.System` derives monitoring from the built service graph. Each service
gets queue-depth gauges, and each processor gets:

| Metric | Meaning |
|---|---|
| `<service>.<queue>.depth` | Tasks buffered in the named queue |
| `<service>.<processor>.served` | Cumulative completions |
| `<service>.<processor>.backlog` | Tasks delivered to the processor but not dispatched |
| `<service>.<processor>.inflight` | Tasks currently in service |
| `<service>.<processor>.utilization` | `inflight / Budget` in permille, omitted when Budget is 0 |
| `<service>.<processor>.sojourn_ms` | Completion time minus `Task.BornMs`, as a histogram |

`Run()` returns `Result.Metrics`; use `Metrics.Gauge`, `Metrics.Counter`, and
`Metrics.Histogram` by name. Gauge means are `float64`; a mean of 0.5 is not
truncated. Histograms are integer log-scale buckets with `MeanMs()` and
percentiles.

**Read the processor, not only the queue.** The pump moves work out of the
in-port queue into the processor's input buffer before it is dispatched.
A queue-depth gauge alone looks empty while the processor is backlogged. The
automatic `backlog` gauge exists for exactly this reason.

### Hooks with a `TopologyBuilder`

The examples use a plain builder and a per-tick hook:

```go
queueLen := &experiment.WarmupMean{WarmupMs: 100_000}
systemLen := &experiment.WarmupMean{WarmupMs: 100_000}
b.AddHook(func(now core.SimTime) {
    waiting := float64(q.Len() + p.InputLen())
    queueLen.Observe(now.Int64(), waiting)
    systemLen.Observe(now.Int64(), waiting+float64(p.InFlight()))
})
```

Hooks run after the queue drain and the processor tick at each pump boundary.
A time average of the samples is the time-average queue length. For a
processor-stage metric, include both `InputLen` and `InFlight`: the former is
the waiting line, the latter is in service. The `System` metrics do this for
you.

### Throughput and Little's law

Measure throughput over the same window as the queue length: record
`p.Served()` at the warm-up boundary, then divide the difference by the
post-warm-up duration. With sojourn `W`, system length `L`, and throughput
`λ`, a correct model satisfies `L = λW` in steady state. The
validation package checks this on every case.

## Warm-up

Delete the transient, not just the first few samples. `experiment.WarmupMean`
is a running mean that ignores observations before a simulated time:

```go
wm := &experiment.WarmupMean{WarmupMs: 40_000}
b.AddHook(func(now core.SimTime) {
    wm.Observe(now.Int64(), float64(p.InputLen()))
})
// after Run:
meanQueueLen := wm.Mean()
```

Observations at exactly `WarmupMs` are retained; a zero warm-up retains
everything. For task-level metrics, filter tasks whose `BornMs` (or completion
time) is before the horizon. A running mean does not shorten a long
autocorrelated run; it only removes the initial transient.

Warm-up length depends on the model. Open queues at 80% utilization settle in
tens of service times. Closed networks can be slower: the machine-repair
example starts with every machine up and uses a 100 s warm-up for a 400 s run.
If a metric still trends at the end of a run, lengthen the warm-up or the
horizon rather than averaging over the transient.

## Replications

One run is one sample. `experiment.Run` turns a model into evidence:

```go
res, err := experiment.Run(experiment.Config{
    RootSeed:     2026,
    Replications: 30,
    Parallel:     4,
    Parameters: map[string]any{
        "model": "mm1", "rho": 0.8, "service_ms": 100,
    },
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

- Each replication gets a seed derived from `RootSeed` and its index. The
  derivation is stable, so the seeds are reproducible across processes.
- `RunFunc` is called once per replication and may run concurrently when
  `Parallel > 1`. It must build a fresh simulation and must not share mutable
  state between calls.
- `Confidence` defaults to 0.95; intervals are two-sided t intervals over the
  replication means.
- `Result.Replications` keeps every seed and metric; `Result.Metrics` is
  sorted by name.
- Fixed seeds make a run reproducible. Do not choose a seed because it makes a
  test pass: choose the horizon and replication count from the precision you
  need.

Queueing metrics at high utilization are sensitive to the realized load. A 1%
high arrival draw can move an M/M/1 queue length at `ρ = 0.8` by about
5%. The validation suite uses a 1000 s horizon for that case, and 400 s for
the less sensitive ones. If a confidence interval is too wide, add simulated
time or replications; do not narrow the theory check.

## Export

`Result.Export(dir)` writes three files:

| File | Contents |
|---|---|
| `replications.csv` | `seed,<metric>...`, one row per replication |
| `summary.csv` | `metric,mean,sd,ci_low,ci_high,n` |
| `manifest.json` | Root seed, per-replication seeds, replication count, confidence, parameters, Go version, module version, VCS revision |

The manifest is the reproducibility record: archive it with the CSVs and the
commit you ran. Metric names and JSON keys are sorted, so exports are stable.

```go
if err := res.Export("results/mm1"); err != nil {
    return err
}
```

## Validation

`go test -v ./validation` runs the analytic checks. Each case builds a model
with fixed seeds, runs independent replications, and asserts:

1. The closed-form mean wait is inside the 95% replication CI.
2. The closed-form mean queue length is inside the same CI.
3. Little's law `L = λW` holds on the simulation's own estimates,
   within 1% of `L`. The finite-window boundary term is roughly `W/T`,
   at most about 0.2% for these runs.

The cases are M/M/1 at `ρ = 0.5` and `0.8`, M/M/4 at `ρ = 0.8`
(Erlang C), M/D/1 at `ρ = 0.8` (Pollaczek-Khinchine), a two-station
Jackson tandem at `ρ = 0.8` per station, and a 10-machine, 2-repairer
M/M/c//N model. The whole package takes about 25 seconds.

### Measured limits

The validation suite is also a measurement of the library's discrete-time
limits. Two results are worth knowing:

- **Exponential rounding is unbiased at 10 ms and above.** Each exponential
  service draw is rounded to the nearest millisecond. On a saturated server
  the rounded mean matches the raw draw mean within 0.01 ms at means of 10,
  100 and 500 ms, and the effective service time (horizon ÷ completions)
  matches the draws within 0.5%. Below about 10 ms the whole-millisecond grid
  does distort results; see the pump notes in `model/README.md`.
- **High-load machine repair reads about 2% high.** With 10 machines, 2
  repairers, MTBF 1250 ms, MTTR 500 ms (repair utilization about 97%), 40
  replications at 400 s gave Lq 3.255 with CI [3.204, 3.307] against the
  birth-death value 3.195, and mean wait 852.7 ms with CI [831.5, 873.8]
  against 821.6. The cause is not yet established; the 1 ms dispatch grid is
  the leading suspect. The validated case uses MTBF 1000 ms and MTTR 100 ms
  (repair utilization about 45%), where the analytic values are inside the
  CIs. If you model a repair shop near 100% utilization, treat the last few
  percent as approximate.

These are limits of a 1 ms discrete simulation, not a reason to loosen a
check. Keep mean service times at 10 ms or more, keep utilization away from
1 when you need quantitative accuracy, and validate the operating point you
actually care about.

### Adapting the suite

Change the parameters in the test case, run `go test -run TestMM1 -v
./validation`, and inspect the printed means and intervals. If a case is too
noisy, lengthen its horizon or add replications. If a case is too slow, trim
replications before trimming the horizon: the realized load must stay close
to nominal, and the high-`ρ` M/M/1 case needs that more than the others.

## Where to go next

- [`examples/`](../examples/) for the four complete programs and their
  adaptation notes.
- [`examples/custom-scenario`](../examples/custom-scenario/README.md) for a
  full `lab.Scenario` with knobs, charts, a digest, and the standard CLI.
- [`model/README.md`](../model/README.md) for the primitives, `System`,
  faults, capture, and the determinism contract.
- [`experiment`](../experiment/experiment.go) for the replication runner, CIs,
  warm-up helper, and exports.
- [`validation`](../validation/doc.go) for the analytic tests.
