---
title: Specs
weight: 3
---

A spec is a JSON file that describes a queueing network: which classes arrive, which stations serve them, and how tasks move between stations. `queuesim analyze` resolves one spec, runs every backend that accepts it, and compares the answers.

## The five parts

| Part | What it holds |
|---|---|
| Header | `name` and `time_unit` |
| `parameters` | Named numbers that any number field can reference as `"$name"` |
| `classes` | Open classes with arrivals, or closed classes with populations |
| `stations` | Servers, disciplines, capacities and service distributions |
| `routing` | One probability row per place a task can be |

The header and the last three parts are required. `parameters` is optional. The file is strict JSON: an unknown key, a trailing value, or a string where a number belongs is an error. [The reference](reference/) lists every field and the checks Resolve makes.

## A minimal spec

An M/M/1 queue with mean interarrival time 125 ms and mean service time 100 ms. The load is \(0.8\).

{{< spec "examples/spec-mm1" >}}

`classes` says one open class `job` arrives with exponential interarrival times. `stations` says one server `q` serves it with exponential service times. `routing` says every arrival enters `q` and every departure leaves through `sink`.

```sh
queuesim analyze examples/specs/spec-mm1.json -truncation 100
```

The `-truncation` flag gives the CTMC a finite state space, because an open M/M/1 queue is unbounded. `bounds`, `jackson`, `ctmc` and `simulate` then solve it, `mva` refuses because the class is open, and the report ends with `cross-checks: 27 comparisons, 0 flagged`.

## From file to answers

1. **Parse** reads the JSON. Unknown fields and values of the wrong type stop here.
2. **Resolve** substitutes `"$name"` references, applies `-set` overrides, validates every class, station and distribution, and solves each class's traffic equations. It reports every problem it finds, not just the first.
3. **Analyze** asks each backend whether it accepts the resolved model, runs the ones that do, and compares answers for the same station, class and measure.

The resolved model has a visit ratio for every class and station, so each backend sees the same demands: visits times mean service time. That common model is why an exact answer, a bound and a simulation can be compared directly.

## Where to go next

- [Reference](reference/) for every field, its type, its default and the checks Resolve makes.
- [Distributions](distributions/) for `exp`, `det`, `erlang`, `hyperexp`, `uniform` and `lognormal`, and the backends that take each.
- [Disciplines](disciplines/) for `fcfs`, `ps`, `lcfs-pr`, `priority`, delay stations and capacities.
- [Routing](routing/) for `source`, `sink`, open and closed classes, and the traffic equations.
- [Parameters](parameters/) for `"$name"` references, `-set` and parameter sweeps.
- [Errors](errors/) for every message Parse and Resolve can produce.
- [Your first model](../start/first-model/) builds a three-tier network and reads a full report.
- [Backends](../backends/) compares what each backend accepts.
