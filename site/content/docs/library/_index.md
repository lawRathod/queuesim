---
title: Go library
weight: 6
---

Use the Go library when the mechanism is part of the question: a retry that returns to the same queue, a poller that waits for work, a fan-out that creates more work, a timeout that drops a task, or a recorded trace replayed at fixed times. A spec describes a stationary network; a Go program describes what happens to each task.

## What a spec cannot express

| Model feature | Spec | Go library |
|---|---|---|
| Independent tasks with fixed routing | yes | yes |
| Retry after failure, with per-attempt state | no | yes |
| Long-poll, parked workers, or sync-match | no | yes |
| Fan-out, join, or a chain of dependent tasks | no | yes |
| A timeout or drop at one stage | no | yes |
| A fixed arrival trace replayed at given times | no | yes |
| Routing or service that depends on a task's history | no | yes |

The same distinction appears in the [first model](../start/first-model/): a spec is enough when tasks are independent and the network is fixed. Once a task's attempt number changes its next stop, or an idle worker changes when work starts, the model needs code.

## The shape of a model

A model is a [`core.Simulation`](https://pkg.go.dev/github.com/lawRathod/queuesim/godes/core#Simulation) plus a [`model.TopologyBuilder`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#TopologyBuilder). The builder owns named queues, processors, and networks. `Feed` wires a queue to a processor, `Connect` wires a completion to a downstream queue, and `SetEnd` sets the simulated horizon. An arrival source injects tasks into one queue.

A [`model.Task`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#Task) carries four fields:

| Field | Meaning |
|---|---|
| `ID` | Identifies the logical job across retries and stages |
| `Attempt` | The 1-based execution attempt |
| `Class` | Selects class routing and per-class service |
| `BornMs` | The scheduled arrival time, used for sojourn and deadlines |

The pump runs every simulated millisecond by default. Dispatch is exact-time: a completion starts the next buffered task at the same instant, and a direct queue handoff starts the downstream processor at the arrival instant. The pump boundary catches future-dated work and drives sampling. The final pump tick disarms exact-time dispatch, so events already scheduled at the horizon still fire but no new service starts past it.

Use a named simulation substream for every random draw, for example `sim.Substream("mm1.service")`. The same seed and the same draw order then produce the same trace on every machine.

## A minimal M/M/1

The program below creates one queue, one server, and a Poisson source, then runs 200 simulated seconds. The full version in [`examples/mm1`](https://github.com/lawRathod/queuesim/tree/main/examples/mm1) adds a warm-up, samples queue and system length and sojourn, and runs 20 replications.

```go
package main

import (
	"fmt"

	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

func main() {
	sim, err := core.NewSimulation(2026, core.FIFOPolicy{})
	if err != nil {
		panic(err)
	}
	b := model.NewTopologyBuilder(sim)
	b.AddQueue("waiting", 0)
	b.AddProcessor(model.ProcessorConfig{
		Name:        "server",
		Budget:      1,
		ServiceRate: 1.0 / 100.0, // per simulated millisecond
		ServiceSrc:  sim.Substream("mm1.service"),
	})
	b.Feed(b.Queue("waiting"), b.Processor("server"))
	b.SetEnd(200_000)

	src := model.NewPoissonSource(sim, model.ArrivalConfig{
		Queue: b.Queue("waiting"),
		EndMs: 200_000,
		Name:  "mm1.arrivals",
	}, 0.008) // 8 per second
	src.Start()

	topo, err := b.Build()
	if err != nil {
		panic(err)
	}
	topo.Run()
	fmt.Printf("%d arrivals, %d completions\n",
		src.Count(), b.Processor("server").Served())
}
```

The example prints the simulated means beside the M/M/1 values:

```sh
go run ./examples/mm1
```

```text
M/M/1 queue: rho=0.80, mean service 100 ms
20 replications x 200 s, warm-up 20 s, root seed 2026

mean queue length         3.472  [    3.057,     3.887]       3.200  inside CI
mean wait (ms)          430.591  [  380.308,   480.874]     400.000  inside CI
mean system length        4.274  [    3.848,     4.700]       4.000  inside CI
mean sojourn (ms)       530.591  [  480.308,   580.874]     500.000  inside CI
throughput (1/ms)         0.008  [    0.008,     0.008]       0.008  inside CI
```

Each row is an across-replication mean with a 95% confidence interval. The last column is the closed-form value.

## The example programs

| Program | Model | Closed form |
|---|---|---|
| [`examples/mm1`](https://github.com/lawRathod/queuesim/tree/main/examples/mm1) | One server, Poisson arrivals, exponential service | M/M/1 |
| [`examples/mmc`](https://github.com/lawRathod/queuesim/tree/main/examples/mmc) | Four servers sharing one waiting line | Erlang C |
| [`examples/tandem`](https://github.com/lawRathod/queuesim/tree/main/examples/tandem) | Two single-server stages in series | Jackson tandem |
| [`examples/machine-repair`](https://github.com/lawRathod/queuesim/tree/main/examples/machine-repair) | 10 machines, 2 repairers, closed loop | M/M/c//N |

Each program runs independent replications and prints the closed-form value beside the replication confidence interval. Run one from the repository root with `go run ./examples/mm1`.

## The pages

| Page | What it covers |
|---|---|
| [Arrivals](arrivals/) | Poisson, renewal, and replay sources, and the whole-millisecond grid |
| [Service and capacity](service/) | Service distributions, per-class service, station capacity, and blocking |
| [Routing](routing/) | Broadcast, weighted, class, exits, and lossy links |
| [Metrics and hooks](metrics/) | Automatic metrics, per-tick sampling, and completion hooks |
| [Experiments and export](experiments/) | Warm-up, replications, confidence intervals, and CSV export |
| [Scenarios and dashboard](scenarios/) | `lab.Register`, `cli.Main`, knobs, charts, and the dashboard |
| [Case studies](case-studies/) | Temporal and Tasqueue, condensed from their models |

The [spec reference](../specs/reference/) covers the declarative side. The [simulate backend](../backends/simulate/) uses the same whole-millisecond rules for spec models.
