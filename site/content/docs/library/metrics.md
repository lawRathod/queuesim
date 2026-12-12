---
title: Metrics and hooks
weight: 4
---

Every model has two observation surfaces: the automatic monitor on a `model.System`, and the hooks on a `TopologyBuilder`. Use the monitor when your model is built from services; use hooks when you wire primitives directly, as the examples do.

## Automatic metrics

A [`model.System`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#System) registers metrics from the built service graph. `System.Run()` returns a [`Result`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#Result) with `Metrics` and `Digest`. The service-level surface is [`NewSystem`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#NewSystem): declare named [`Service`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#Service) values with `Build` closures, wire them with `Connect`, and call `Run`. The metric names are the service name, the component name, and the measure:

| Metric | Meaning |
|---|---|
| `<service>.<queue>.depth` | Tasks buffered in that queue |
| `<service>.<worker>.completed` | Completed worker executions |
| `<service>.<processor>.served` | Cumulative completions |
| `<service>.<processor>.blocked` | Tasks rejected by the station's `Capacity` |
| `<service>.<processor>.backlog` | Tasks delivered to the processor but not yet dispatched |
| `<service>.<processor>.inflight` | Tasks currently in service |
| `<service>.<processor>.utilization` | `1000 * inflight / Budget`; omitted when `Budget` is 0 |
| `<service>.<processor>.sojourn_ms` | Completion time minus `Task.BornMs`, as a histogram |

The utilization gauge is in permille. A value of 500 means half the budget is busy. The sojourn histogram is integer-bucketed but its `MeanMs` is fractional; `P50Ms`, `P90Ms`, and `P99Ms` are available on the summary.

Read the processor, not only the queue. Delivery moves work out of the queue and into the processor's input buffer or service before it is dispatched. A queue-depth gauge can read zero while the processor is backlogged. The automatic `backlog` gauge exists for that reason.

Use [`Metrics.Counter`](https://pkg.go.dev/github.com/lawRathod/queuesim/model/monitor#Metrics.Counter), `Metrics.Gauge`, and `Metrics.Histogram` by name. A gauge mean is a `float64`, so a mean of 0.5 is not truncated. The `Digest` is the canonical serialization of the same metrics and is the replay contract.

## Hooks on a builder

`TopologyBuilder.AddHook` registers a per-pump-tick observer. Hooks run after the queue drain and the processor tick at each boundary. A completion or direct handoff can dispatch between boundaries, so those dispatches appear in the next sample.

The pattern from `examples/mm1` samples the waiting line and the whole system, then ignores the transient with `WarmupMean`:

```go
waiting := b.Queue("waiting")
server := b.Processor("server")
queueLen := &experiment.WarmupMean{WarmupMs: 20_000}
systemLen := &experiment.WarmupMean{WarmupMs: 20_000}

b.AddHook(func(now core.SimTime) {
	waitingLen := float64(waiting.Len() + server.InputLen())
	queueLen.Observe(now.Int64(), waitingLen)
	systemLen.Observe(now.Int64(), waitingLen+float64(server.InFlight()))
})
```

`InputLen` is the waiting line, `InFlight` is the tasks in service, and `Served` is the cumulative completion count. Measure throughput over the same window as the queue length: record `Served()` at the warm-up boundary, then divide the difference by the post-warm-up duration.

A processor also has task-level hooks:

| Hook | When it runs | Use for |
|---|---|---|
| `OnArrive` | Once per task offered to the station, with `admitted` | Admission and drop counts |
| `OnComplete` | Once per completed service, before routing | Service time and sojourn |
| `OnExit` | Once per task that leaves the network | End-to-end sojourn with feedback |

All three are read-only observers on the simulation path. They may not schedule events, draw RNG, or mutate the simulation. `OnExit` runs after routing has decided that the task leaves, so it can see a sojourn that spans several visits.

For a long run, Little's law \(L = \lambda W\) is a useful check on the sampled means: system length equals throughput times sojourn. The library does not enforce it; the [validation page](../../trust/validation/) explains the checks the site relies on.

The [simulate backend](../../backends/simulate/) applies the same sampling rules to spec models.
