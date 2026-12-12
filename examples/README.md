# Examples

Runnable queueing models built on the public `model`, `experiment`, and
`godes/core` packages. Each program runs independent replications and prints
the closed-form value beside the replication confidence interval.

| Directory | Model | Closed form |
|---|---|---|
| [mm1](mm1/README.md) | One server, Poisson arrivals, exponential service | M/M/1 |
| [mmc](mmc/README.md) | Four servers sharing one waiting line | Erlang C |
| [tandem](tandem/README.md) | Two single-server stages in series | Jackson tandem |
| [machine-repair](machine-repair/README.md) | 10 machines, 2 repairers, closed loop | M/M/c//N |

Run one from the repository root:

```bash
go run ./examples/mm1
```

[`custom-scenario`](custom-scenario/README.md) is a different kind of example:
a complete `queuesim` binary with its own `lab.Scenario`, registered beside
the built-in models, so the standard `list`, `run`, `export`, and `serve`
commands work.

The cookbook in [docs/modeling.md](../docs/modeling.md) covers arrivals,
service distributions, routing, metrics, warm-up, replications, export, and
validation. The [`validation`](../validation/doc.go) package turns the same
closed-form comparisons into tests.
