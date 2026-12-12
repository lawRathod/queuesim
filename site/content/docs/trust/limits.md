---
title: Known limits
weight: 5
---

queuesim solves steady-state queueing networks from a JSON spec. It is not a general discrete-event modelling language, and several modelling questions are outside what a spec can express. This page lists the limits that most often change an answer or refuse a model.

## Time is whole milliseconds

The simulator advances in whole simulated milliseconds. Every service time and every arrival gap is rounded to the nearest millisecond. A spec in seconds is scaled by 1000 before it reaches the simulator and converted back afterwards.

Rounding is accurate when the mean is well above the grid. The measured results in the modelling guide are:

- On a saturated server, the rounded mean service time matches the raw draw mean within 0.01 ms at means of 10, 100 and 500 ms.
- The effective service time, horizon divided by completions, matches the draws within 0.5%.
- Below about 10 ms, the 1 ms grid is a visible fraction of the service time and distorts results.

The simulator still runs a service mean below 10 ms, but it adds a note naming the station and class:

```text
note (simulate): service mean below the simulator's 10 ms clock: q/job 5 ms
```

The distortion is measurable. A 5 ms exponential service at 50% load, run with 30 replications, read utilization 0.506506 ±0.00188396 against the exact 0.5. At that point the flags are the clock, not the model. Keep mean service times and mean interarrival times at 10 ms or more. For a shorter time unit, scale the whole spec rather than relying on sub-millisecond effects.

The same grid applies to arrivals. Poisson and renewal sources keep a fractional carry, so rounding does not accumulate drift, but a mean gap below about 10 ms is a poor approximation of the continuous process.

## The default horizon is capped

The default horizon targets about 20,000 completions at the reference point. It is capped at 1,000,000 simulated milliseconds, because the simulator steps every millisecond and a slow model would otherwise take minutes. When the cap applies, the report says so: `note (simulate): default horizon capped at 1000000 ms, about 8000 completions at the reference point instead of 20000; set Horizon for tighter intervals`.

In the `web-tier` example the cap yields about 8,000 completions instead of 20,000. The cap applies only to the default. An explicit `-horizon` larger than 1,000,000 ms is honoured, at proportionate cost. The default warm-up is one tenth of the horizon, so a longer horizon also gives a longer warm-up unless you set `-warmup`.

## Simulation serves FCFS only

The simulator refuses any station whose discipline is not FCFS. The refusal names the discipline:

```text
simulate: station q: the simulator serves FCFS only, not ps
```

{{< spec "examples/trust-ps" >}}

This spec is a single PS station. `bounds` and `jackson` solve it directly, and `ctmc` can with `-truncation`; the simulator cannot. The same refusal appears for `lcfs-pr` and `priority`. Use `ctmc` for a small PS or priority model, `jackson` for a product-form PS model, or `simulate` after changing the discipline to `fcfs`. The simulator does not approximate another discipline.

## MVA multi-server needs one class

MVA handles several servers at an FCFS station when the network has one closed class. With two or more closed classes, every queueing station must have one server. MVA stops with `mva: station q: mva does not handle more than one server per station with two or more closed classes`.

The reason is that the multiclass recursion is not load dependent. A multi-server station with two classes needs the marginal queue-length distribution to depend on how many servers are busy, and MVA does not carry that state. Use `ctmc` for a small model or `simulate` for a larger one. The population lattice is also capped at 10 million points, so a large multiclass model refuses before it runs out of memory.

## The CTMC state space grows quickly

The CTMC is exact for the models it accepts, but its cost is the number of reachable states. The default cap is 1,000,000 states. A larger model stops with:

```text
ctmc: state space exceeds MaxStates=10
```

Raise `-max-states` if you have the memory and time. A model with several classes at one FCFS station and different service means uses an ordered queue; its state count grows exponentially with the number of tasks held, and the error says `ctmc: state space exceeds MaxStates=100; queue order makes the state space grow exponentially`.

An open class at an unbounded station also needs `-truncation`, which caps the tasks held at each such station. Truncation trades exactness for a finite state space. The result reports the probability mass at the truncation boundary. A cap that is too small biases the exact answer and can produce cross-check flags; the web-tier spec at `-truncation 15` still leaves \(2.0299 \times 10^{-7}\) mass at the boundary and flags three comparisons at the default tolerance. Increase truncation, reduce the model, or use `simulate` when the state space is too large.

## Jackson and the CTMC need Poisson arrivals

Both exact product-form backends require exponential arrivals for every open class:

```text
jackson: class job: jackson needs Poisson (exp) arrivals, not erlang
ctmc: class job: the ctmc needs Poisson (exp) arrivals, not erlang
```

Jackson also requires every class to be open. The CTMC accepts closed classes, but a non-exponential arrival process is outside its state representation. `bounds` accepts any arrival distribution but returns bounds based on means. `simulate` accepts renewal arrivals and is the backend to use when the arrival process itself matters.

## The simulator routes per station, not per class

A processor in the simulator has one routing plan. Classes that share a station must therefore have the same routing row, unless each class has a single deterministic destination or exit. Otherwise the simulator refuses the station with `simulate: station s1: classes at this station have different routing rows, and class "a" has more than one possible destination or an exit; the simulator routes per processor, not per class`.

{{< spec "examples/trust-routing" >}}

Classes `a` and `b` share `s1` but send different fractions to `s2`. `jackson` solves the spec, `ctmc` can with `-truncation 30`, and `simulate` refuses. If you need class-dependent probabilistic routing, use `ctmc` for a small model, split the station so each processor sees one row, or build a custom model with the `model` package. Do not expect the simulator to approximate one row by another.

## Parameterised routing rows are hard to override

A routing entry is a number or a single `$parameter` reference. There is no arithmetic in the spec language, so a split such as “with probability \(p\), otherwise the rest” cannot be written as one expression. The `web-tier` spec writes

```json
"app": {"db": "$db_share", "sink": 0.3}
```

and the two entries sum to 1 only while `db_share` is 0.7. Overriding it alone breaks the row:

```sh
queuesim analyze examples/specs/web-tier.json -set db_share=0.5
```

```text
queuesim: spec: invalid:
  class "req" routing from "app": probabilities sum to 0.8, want 1
```

Parameterise both branches and override both, or edit the row. A parameter override is validated after substitution; it cannot repair a row that no longer sums to 1.

## Not expressible from a spec

Three common modelling features have no spec representation:

- **Fork-join.** A routing row sends one task along one path. There is no join node that waits for siblings, and no way to express a task that must wait for several others.
- **Class switching.** A task's class is set when it enters and stays fixed. Routing is per class; a task cannot become another class at a station.
- **Transient analysis.** Every spec backend reports a steady-state or stationary answer. The simulator discards a warm-up period and reports replication means. `analyze` does not produce time-indexed probabilities or a confidence band over simulated time. Use the dashboard and the scenario models for a timeline, not a spec.

If your model needs one of these, the spec backends are the wrong tool. The `model` and `lab` packages support more general topologies, but they require Go code and their results are not cross-checked by `analyze`.

## See also

- [Cross-check rules](../cross-checks/) for what a flag means when a backend is approximate.
- [Confidence](../confidence/) for when a miss is sampling noise rather than a model limit.
- [Validation suite](../validation/) for the cases that are checked against theory.
