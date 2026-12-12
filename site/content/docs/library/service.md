---
title: Service and capacity
weight: 2
---

A processor turns waiting tasks into completions. Choose a service time, set how many tasks run at once, and decide whether the station may drop work when it is full.

## Service time

[`ProcessorConfig`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#ProcessorConfig) accepts three service models. The first one set wins:

| Field | Value | Precedence |
|---|---|---|
| `ServiceDist` | Samples a service time in simulated milliseconds | highest |
| `ServiceRate` | Exponential rate per simulated millisecond; draws from `ServiceSrc` | middle |
| `ServiceMs` | Fixed service time | lowest |

`ServiceDist` accepts any type with `Sample() float64`, including the continuous distributions in [`godes/core/dists`](https://pkg.go.dev/github.com/lawRathod/queuesim/godes/core/dists). Build it on a named substream:

```go
b.AddProcessor(model.ProcessorConfig{
	Name:        "server",
	Budget:      4,
	ServiceDist: dists.NewUniform(50, 150, sim.Substream("server.service")),
})
```

An exponential `ServiceRate` draws one value per service in dispatch order from `ServiceSrc`. The source must belong to this simulation, normally `sim.Substream("server.service")`. `NewProcessor` panics when a positive rate has no source:

```text
model: NewProcessor %s requires ServiceSrc when any ServiceRate > 0
```

`ServiceDist` takes precedence over `ServiceRate`, so a processor with both uses only the distribution and does not need `ServiceSrc` for it.

### Per-class service

[`ClassService`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#ClassService) gives one processor a different service time per class. A task whose class has an entry uses that entry for every field; every other class uses the processor defaults. A class entry with only `ServiceMs` does not inherit the processor's `ServiceDist`.

```go
b.AddProcessor(model.ProcessorConfig{
	Name:      "triage",
	ServiceMs: 100, // classes without an entry
	ClassService: map[model.TaskClass]model.ClassService{
		model.TaskActivity:   {ServiceMs: 5},
		model.TaskWfSchedule: {ServiceRate: 1.0 / 20.0},
	},
	ServiceSrc: sim.Substream("triage.service"),
})
```

Exponential class services draw from the processor's `ServiceSrc`, so the draw order stays deterministic.

### The whole-millisecond warning

Every sampled service time is rounded to the nearest integer millisecond. A fixed `ServiceMs` is already an integer. `ServiceDist` samples are rounded after the draw, and exponential `ServiceRate` draws are rounded the same way.

This matters when the mean is close to the grid. At a 100 ms mean, one millisecond is 1% of the service time. At a 1 ms mean, the grid is the whole service time. Keep mean service times at 10 ms or more when the shape of the distribution matters; treat a shorter mean as a model of a slotted system.

A `ServiceDist` sample that is NaN, infinite, or negative panics at dispatch with `model: processor %s: service distribution returned invalid sample %v`. A zero sample is allowed and completes at the current instant.

## Capacity and blocking

Two limits are easy to confuse:

| Limit | Field | Counts | Effect |
|---|---|---|---|
| Concurrent service | `ProcessorConfig.Budget` | Tasks in service | Extra tasks wait in the input buffer |
| Station size | `ProcessorConfig.Capacity` | Waiting plus in service | Excess tasks are counted by `Blocked` and dropped |
| Queue size | `TaskQueueConfig.Capacity` | Tasks buffered in that queue | New adds are rejected and counted by `Rejected` |

`Budget: 1` is a single server. `Budget: c` is a pool of `c` servers. `Budget: 0` is unlimited concurrency.

`Capacity: 0`, the default, leaves the station unbounded. A positive capacity admits a task only while the input buffer plus in-flight service is below it. A task beyond the limit is dropped at once: it is not forwarded, runs no completion hook, and never enters the input buffer. `Processor.Blocked()` counts every such task. `OnArrive` still observes the task, with `admitted=false`.

```go
b.AddProcessor(model.ProcessorConfig{
	Name:     "server",
	Budget:   1,
	Capacity: 5, // at most five tasks at the station
	ServiceMs: 100,
})
```

A single-server station with capacity \(K\) and an unbounded queue in front is M/M/1/K when service is exponential. A processor with `Budget: c` and `Capacity: c` is an M/M/c/c loss system. The queue limit is separate: it bounds only that queue's own buffer. A queue that feeds a processor drains into the processor immediately, so a queue capacity alone does not bound the station.

For a spec model, `queuesim analyze` reports station blocking from the `capacity` field. `queuesim analyze examples/specs/mm1k.json` reports 7 comparisons and 0 flagged for its M/M/1/K model.
