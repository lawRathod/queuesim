---
title: Routing
weight: 3
---

A processor routes each completion to its output edges: all of them, one by weight, or the one for the task's class. `Feed` connects a queue to a processor; `Connect` connects a processor completion to a downstream queue.

## Broadcast and fan-out

`RouteBroadcast` is the default and the zero value of [`RouteMode`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#RouteMode). Every completed task goes to every output edge. This is fan-out: connect the same processor to two queues and each completion is added to both.

```go
b.AddProcessor(model.ProcessorConfig{Name: "split"})
b.Connect(b.Processor("split"), b.Queue("left"), nil)
b.Connect(b.Processor("split"), b.Queue("right"), nil)
```

A fan-out duplicates the task's future work. If the two branches each have a service stage, the offered load in each branch is the arrival rate, not half of it.

## Weighted routing

Set the processor's `Route` field to [`RouteProbabilistic`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#RouteProbabilistic) and give it a deterministic `RouteSrc`. Each completion draws exactly one uniform value, selects one edge in connection order, and falls through to `ExitWeight` last. Every completion draws, including a completion that exits.

```go
b.AddProcessor(model.ProcessorConfig{
	Name:       "check",
	Route:      model.RouteProbabilistic,
	RouteSrc:   sim.Substream("check.route"),
	ExitWeight: 0.1,
})
b.ConnectWeighted(b.Processor("check"), b.Queue("pass"), nil, 0.6)
b.ConnectWeighted(b.Processor("check"), b.Queue("fail"), nil, 0.3)
```

Weights must be finite and non-negative, and the weights plus `ExitWeight` must have a positive total. Build returns an error naming the processor when they do not:

```text
model: processor %s: routing weights must sum to a positive total
```

A probabilistic processor with no `RouteSrc` also fails at Build with `model: processor %s: RouteProbabilistic requires RouteSrc`.

## Class routing

Set the processor's `Route` field to [`RouteByClass`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#RouteByClass) to send each completion to the edge whose `TaskClass` matches the task. It draws no randomness. A task with no matching edge exits the network. Register one edge per class with `ConnectClass`:

```go
b.AddProcessor(model.ProcessorConfig{Name: "triage", Route: model.RouteByClass})
b.ConnectClass(b.Processor("triage"), b.Queue("activity"),
	nil, model.TaskActivity)
b.ConnectClass(b.Processor("triage"), b.Queue("workflow"),
	nil, model.TaskWfSchedule)
```

Two edges with the same class on one processor fail at Build with `model: processor %s: duplicate class %d output edge`. The same task class can also select a per-class service time through `ClassService` on that processor.

## Exits and hooks

A task can leave the network in two ways: a weighted draw that lands on `ExitWeight`, or a task with no class edge. Both increment `Processor.Exited()` and run the processor's `OnExit` hooks.

`OnComplete` runs before routing, so it cannot tell whether the task will leave. Use `OnExit` for end-to-end sojourn in a network with feedback:

```go
app.OnExit(func(task model.Task, at core.SimTime) {
	sojourn := at.Int64() - task.BornMs
	// record after the warm-up horizon
})
```

A task that exits still runs `OnComplete` first. Both hooks are read-only observers: they run on the simulation path, so they may not schedule events, draw RNG, or mutate the simulation.

## Lossy and delayed links

A [`Network`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#Network) adds delay, jitter, and loss to one edge. Pass it as the third argument to `Connect`:

```go
link := b.AddNetwork(model.NetworkConfig{
	Name:     "wan",
	DelayMs:  5,
	JitterMs: 2,
	DropRate: 0.01,
	LinkSrc:  sim.Substream("wan"),
}).Network("wan")
b.Connect(b.Processor("server"), b.Queue("remote"), link)
```

`LinkSrc` is required when `DropRate > 0` or `JitterMs > 0`; without it, `NewNetwork` panics with `model: NewNetwork requires LinkSrc when DropRate > 0 or JitterMs > 0`. A dropped task is counted by `Processor.Dropped()` and does not reach the destination queue. `Connect(proc, queue, nil)` is a direct zero-cost edge.

Do not mix edge kinds on one processor. A weighted or class edge on a broadcast processor, or a plain `Connect` edge on a probabilistic or class processor, fails at Build with `model: processor %s: %s edge cannot be used with %s`.

For a spec model, the routing section of the [spec reference](../../specs/reference/) covers the declarative form. The runtime here follows the same three choices: every edge, one weighted edge, or one class edge.
