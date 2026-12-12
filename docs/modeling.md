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
millisecond (configurable with `SetPump`), delivers due queue and network
work, moves queued tasks into the processors they feed, ticks each processor,
then calls the hooks. Dispatch itself is exact-time: a completed service
starts the next buffered task at that instant, and a task added directly to a
queue starts its downstream processor at the arrival instant when capacity is
free. The pump tick catches work whose due time lands on a boundary and
drives hook sampling. A `Task` carries `ID`, `Attempt`, `Class`, and `BornMs`
(the scheduled arrival time).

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

`SetEnd` is the pump horizon. The final tick disarms exact-time dispatch, so
events already scheduled at the horizon still fire and completions in the
tail are not lost, but no new service starts past the horizon. The `System`
authoring surface (see [`model/README.md`](../model/README.md)) wraps this
pattern with named services and automatic monitoring. The examples use the
builder directly because they need only one or two stages.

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

`ProcessorConfig` accepts three service models, in precedence order:

- `ServiceDist` samples a service time in simulated milliseconds. Any type
  with `Sample() float64` qualifies; the continuous
  [`godes/core/dists`](../godes/core/dists) distributions satisfy it.
  Construct the distribution on a named `sim.Substream` so the same seed
  reproduces the same run. `dists.NewUniform(50, 150, src)` samples
  milliseconds in `[50, 150)`; `dists.NewExponential` is not used here
  because it returns seconds and carries its own seed.
- `ServiceRate` (per simulated millisecond) with a `ServiceSrc` samples an
  exponential service time. `ServiceRate` overrides `ServiceMs`.
- `ServiceMs` is a fixed service time. This is the M/D/1 case.

Each sampled service time is rounded to the nearest millisecond. A sample
that is NaN, infinite, or negative panics with a message naming the
processor. A processor that does not set `ServiceDist` keeps exactly its
previous draws and timings: one exponential draw per service in dispatch
order when `ServiceRate` is set.

`Budget` bounds concurrent service. `Budget: 1` is a single server;
`Budget: c` is an M/M/c server pool. Each processor is a queue, a worker, and
a queue: tasks wait in its input buffer, up to `Budget` are in service, and
completed tasks go to the output edges.

`ClassService` accepts the same three fields per class. A task whose class
has an entry uses that entry instead of the processor defaults, and within
the chosen entry `ServiceDist` beats `ServiceRate`, which beats `ServiceMs`.
A class entry with only `ServiceMs` does not inherit the processor's
`ServiceDist`.

### The whole-millisecond warning

An exponential or `ServiceDist` service time is rounded to the nearest
integer millisecond. The rounding bias shrinks as the mean grows: measured on
a saturated server, the rounded mean matches the raw draw mean within 0.01 ms
at means of 10, 100 and 500 ms. Below about 10 ms the whole-millisecond grid is a visible
fraction of the service time and does distort results.

Rounding is not the only discrete effect, but the pump does not add a
dispatch delay. At the default 1 ms cadence a completion event is scheduled
before the pump event for the same millisecond, so a freed server starts its
next task in that millisecond; a direct queue handoff also starts the
downstream processor at once. The high-load repair case in
[Validation](#validation) confirms this: no completion with available work
waited for a tick. What remains at high utilization is the finite-horizon
variance of a short sample; use a longer horizon when the utilization is
near 1.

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

## Station capacity and blocking

`ProcessorConfig.Capacity` bounds the number of tasks at the station: waiting
in the processor's input buffer plus in service. Zero (the default) is
unbounded and preserves the processor's original behavior. With a positive
capacity, every task delivered by the pump or by a queue's exact-time wake
hook is admitted only while input plus in-flight is below the capacity.
Tasks beyond it are counted by `Processor.Blocked()` and dropped at once:
they run no hooks, are not forwarded, and never enter the input buffer.

This is the service-station bound, not a queue bound. `TaskQueueConfig.Capacity`
limits only that queue's own buffer and rejects new adds with
`TaskQueue.Rejected()`. A queue that feeds a processor drains into the
processor's input immediately, so a queue capacity alone does not bound the
station. Set both when the waiting room and the station are separate limits.

```go
b.AddQueue("waiting", 0) // unbounded waiting room
b.AddProcessor(model.ProcessorConfig{
    Name: "server", Budget: 1, Capacity: 5, // at most 5 at the station
    ServiceRate: 1.0 / 100.0,
    ServiceSrc:  sim.Substream("mm1k.service"),
})
b.Feed(b.Queue("waiting"), b.Processor("server"))
```

A single-server station with capacity `K` and an unbounded queue in front is
M/M/1/K when service is exponential; `Budget: c` with `Capacity: c` is an
M/M/c/c loss system. The `System` monitor exposes the drop count as
`<service>.<processor>.blocked`, next to `served`.

## Routing

`Feed(q, p)` wires a queue to a processor. `Connect(p, q, net)` wires a
processor to a downstream queue, optionally through a `Network` (delay,
jitter, loss). `Connect(p, q, nil)` is a direct zero-cost edge.

A processor's `Route` selects how each completion is sent:

- `RouteBroadcast` (the default, and the zero value) sends every completed
  task to every output edge. This is fan-out: `Connect` twice and each task
  is added to both queues.
- `RouteProbabilistic` sends each completion to exactly one weighted edge,
  in the order they were connected. Set `RouteSrc` to a deterministic
  `dists.Source` (normally `sim.Substream(...)`) and register edges with
  `ConnectWeighted`. `ExitWeight` is the weight of leaving the network
  instead of taking an edge, and is evaluated last. Every completion draws
  exactly one uniform value, including a completion that exits. Weights
  must be finite, non-negative, and sum with `ExitWeight` to a positive
  total; `Build` returns an error naming the processor otherwise.
- `RouteByClass` sends each completion to the edge whose `TaskClass`
  matches `task.Class`, registered with `ConnectClass`. It draws no
  randomness. A task with no matching edge exits. Two edges with the same
  class on one processor are a `Build` error.

A task that exits still runs `OnComplete` hooks and is counted by
`Processor.Exited()`. `OnComplete` runs before routing, so it can't tell
whether the task left. Use `Processor.OnExit` to record end-to-end sojourn
in a network with feedback:

```go
app.OnExit(func(task model.Task, at core.SimTime) {
    sojourn := at.Int64() - task.BornMs // time since the first arrival
})
```

Do not mix edge kinds on one processor: a weighted or
class edge on a broadcast processor (or a plain `Connect` edge on a
probabilistic or class processor) is a `Build` error.

```go
b.AddProcessor(model.ProcessorConfig{
    Name:       "check",
    Route:      model.RouteProbabilistic,
    RouteSrc:   sim.Substream("check.route"),
    ExitWeight: 0.1, // 10% leave the network
})
b.ConnectWeighted(b.Processor("check"), passQueue, nil, 0.6)
b.ConnectWeighted(b.Processor("check"), failQueue, nil, 0.3)
```

For class routing, give each task a class and register one edge per class:

```go
b.AddProcessor(model.ProcessorConfig{Name: "triage", Route: model.RouteByClass})
b.ConnectClass(b.Processor("triage"), activityQueue, nil, model.TaskActivity)
b.ConnectClass(b.Processor("triage"), workflowQueue, nil, model.TaskWfSchedule)
```

For a tandem, each processor has exactly one edge to the next queue. For a fan-out, multiple
edges are exactly what you want, but each edge duplicates the task's future
work.

### Several classes at one station

`ClassService` gives one processor a different service time per class. A task
whose class has an entry uses that entry; every other class uses the
processor's `ServiceDist`/`ServiceRate`/`ServiceMs`. Exponential class
services draw from the processor's `ServiceSrc`, one draw per service in
dispatch order, so a processor without `ClassService` keeps exactly its
original draw sequence. `ArrivalConfig.Class` stamps every task a source
injects; give concurrent sources distinct `Name` and `FirstID` values as
usual.

```go
b.AddProcessor(model.ProcessorConfig{
    Name:      "server",
    ServiceMs: 100, // classes without an entry
    ClassService: map[model.TaskClass]model.ClassService{
        model.TaskActivity:   {ServiceMs: 5},
        model.TaskWfSchedule: {ServiceRate: 1.0 / 20.0},
    },
    ServiceSrc: sim.Substream("server.service"),
})
```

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

**Read the processor, not only the queue.** Queue delivery (a pump drain or an
exact-time handoff) moves work out of the in-port queue and into the
processor's input buffer or service before it is dispatched. A queue-depth
gauge alone can look empty while the processor is backlogged. The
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
you. A completion or direct handoff can dispatch between pump boundaries;
those dispatches are reflected in the next sample.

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
(Erlang C), M/D/1 at `ρ = 0.8` (Pollaczek-Khinchine), an M/G/1 FCFS queue
with uniform service on `[50, 150]` ms (`E[S²] = 10,833.3` ms²), an M/M/1/K
finite station (`K = 5`, `ρ = 0.8`, closed-form and birth-death blocking and
mean system size), Erlang loss M/M/3/3 (offered load `a = 2`, Erlang B), a
two-class M/G/1 FCFS queue with mixed exponential service, a two-station
Jackson tandem at `ρ = 0.8` per station, an M/M/1 with Bernoulli feedback
(`p = 0.5`), an open Jackson network (`lb → app → db → app`), and a
10-machine, 2-repairer M/M/c//N model. The whole package takes about 44
seconds.

### Measured limits

The validation suite is also a measurement of the library's discrete-time
limits. Two results are worth knowing:

- **Exponential rounding is unbiased at 10 ms and above.** Each exponential
  service draw is rounded to the nearest millisecond. On a saturated server
  the rounded mean matches the raw draw mean within 0.01 ms at means of 10,
  100 and 500 ms, and the effective service time (horizon ÷ completions)
  matches the draws within 0.5%. Below about 10 ms the whole-millisecond grid
  does distort results; see the pump notes in `model/README.md`.
- **High-load machine repair is a horizon-length limit, not a dispatch
  limit.** With 10 machines, 2 repairers, MTBF 1250 ms, MTTR 500 ms (repair
  utilization about 97%), root seed 2026, 40 replications at 400 s with a
  100 s warm-up read Lq 3.197, CI [3.136, 3.258], against the birth-death
  value 3.195, and mean wait 834.8 ms, CI [808.9, 860.7], against 821.6. At
  2000 s with a 500 s warm-up (30 replications) the same model reads Lq 3.198,
  CI [3.172, 3.224], and mean wait 822.1 ms, CI [810.8, 833.4]. The pump adds
  no dispatch delay here: in a representative 400 s replication, all 1,573 life and
  1,565 fix completions executed before the pump at their millisecond, and
  every fix completion with a free machine started the next life at the same
  instant. At 97% utilization a 400 s window is noisy; use a longer horizon
  for a tight CI. The validated case (MTBF 1000 ms, MTTR 100 ms) pins the
  moderate-load operating point.

These are limits of whole-millisecond simulated time, not a reason to loosen a
check. Keep mean service times at 10 ms or more, and validate the operating
point you actually care about; give utilization near 1 a long enough horizon.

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
