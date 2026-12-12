---
title: simulate
weight: 5
---

`simulate` runs the spec as a discrete-event simulation and reports each measure as the mean of independent replications with a confidence interval. It is the backend that accepts any service distribution and non-Poisson arrivals, so it can answer models that no exact backend accepts.

## What it accepts

- **FCFS stations** with any server count and any service distribution: `exp`, `det`, `erlang`, `hyperexp`, `uniform` or `lognormal`.
- Open classes with an `exp` arrival process or any renewal arrival distribution.
- Closed classes with a `population` and `ref_station`; closed tasks start at the reference station and circulate.
- Delay stations (`servers: 0`), with any service distribution.
- A finite capacity on a station visited only by open classes, or on a station visited only by closed classes when the capacity covers the whole closed population. A station visited by both open and closed classes is refused even when the capacity covers every closed task.
- Several classes at a station only when they follow the same routing row, or when each class has at most one possible destination or exit.

It does not serve PS, LCFS-PR or priority scheduling. It also does not block and retry a closed task: a capacity that could drop one is refused.

## Example

The web tier from [Your first model](../../start/first-model/) is an open network with one class and exponential service. The default run uses 30 replications at 95% confidence.

{{< spec "examples/web-tier" >}}

```sh
queuesim analyze examples/specs/web-tier.json -backends bounds,jackson,simulate
```

```text
web-tier  (times in ms)

station  class  measure        bounds (bound)      jackson (exact)  simulate (estimate)
lb       all    utilization    0.08                0.08             0.0801431 ±0.000541576
lb       req    throughput     -                   0.008            0.00800656 ±4.50779e-05
lb       req    queue_len      -                   0.0869565        0.0870393 ±0.000657234
lb       req    response_time  -                   10.8696          10.8262 ±0.0515198
app      all    utilization    0.2                 0.2              0.200649 ±0.00129589
app      req    throughput     -                   0.0266667        0.0267214 ±0.000160625
app      req    queue_len      -                   0.802395         0.804925 ±0.00531897
app      req    response_time  -                   30.0898          30.1365 ±0.0800881
db       all    utilization    0.373333            0.373333         0.37442 ±0.0027875
db       req    throughput     -                   0.0186667        0.0187151 ±0.000126473
db       req    queue_len      -                   0.595745         0.598905 ±0.00871565
db       req    response_time  -                   31.9149          31.9836 ±0.293025
network  req    response_time  [156.667, ∞]        185.637          186.15 ±1.12807
network  req    throughput     [0.008, 0.0214286]  0.008            0.00800633 ±4.51103e-05

cross-checks: 24 comparisons, 0 flagged
note (simulate): default horizon capped at 1000000 ms, about 8000 completions at the reference point instead of 20000; set Horizon for tighter intervals
```

The simulated network response time is \(186.15 \pm 1.12807\) ms. The exact Jackson value, 185.637 ms, lies inside that interval, and so does the bound. The run used a horizon of 1,000,000 ms and a warm-up of 100,000 ms. The default horizon would have been 2,500,000 ms, enough for about 20,000 completions at 8 requests per second, but it was capped at 1,000,000 ms, so the run reached about 8,000 completions. The note says so.

A service mean below 10 ms gets a second note. Lower the database mean to 5 ms:

```sh
queuesim analyze examples/specs/web-tier.json -backends simulate -set db_ms=5
```

The database rows and notes from that run:

```text
db       all    utilization    0.0948873 ±0.000698929
db       req    throughput     0.0187148 ±0.000126603
db       req    queue_len      0.1046 ±0.000861727
db       req    response_time  5.50988 ±0.0188067
...
note (simulate): service mean below the simulator's 10 ms clock: db/req 5 ms
note (simulate): default horizon capped at 1000000 ms, about 8000 completions at the reference point instead of 20000; set Horizon for tighter intervals
```

The note names the 5 ms mean. The reported 5.51 ms visit time also includes queueing at the database, so the note is a warning about the clock, not an instruction to correct the estimate. When the service time itself is the quantity you care about, keep its mean at 10 ms or more. [Known limits](../../trust/limits/) covers the rest of the discrete-time behavior.

## Method

**What it compiles to.** Each station becomes an unbounded model queue feeding a processor. The processor's budget is the station's server count, or the delay budget for a delay station. Each visiting class gets its own service distribution, sampled in simulated milliseconds.

An open class becomes a Poisson source when its arrival is exponential, or a renewal source for any other distribution. If the class enters several source stations, a zero-time split router sends each task to one of them. A closed class has no source: its population is placed at the reference station at time 0 and routed from there. The simulator chooses weighted edges when every class served by a station has the same routing row, and per-class edges when the rows differ but each class has one possible destination or exit. The topology runs to the horizon, and a hook samples utilization and queue length every simulated millisecond.

**Units.** The simulator works in milliseconds. If `time_unit` is `s`, every mean service time and the horizon and warm-up are multiplied by 1000, and every exponential rate is divided by 1000. Reported throughputs are multiplied by 1000 and reported times are divided by 1000, so the output stays in the spec's unit. Utilization, queue length and blocking are dimensionless and pass through unchanged.

**The clock.** Simulated time is whole milliseconds. Each service draw is rounded to the nearest millisecond. Arrival gaps keep their fractional part and schedule the next arrival at the floor of the accumulated time, so rounding does not accumulate drift. A service mean below 10 ms is a visible fraction of one clock tick; the run reports it as:

```text
service mean below the simulator's 10 ms clock: db/req 5 ms
```

The note names every station and class whose mean is below 10 ms, in spec order. It is a warning, not a refusal.

**Defaults.** `-reps` defaults to 30 and `-confidence` to 0.95. With no `-horizon`, the simulator picks a horizon that would produce about 20,000 completions at its reference rate:

\[ H = \frac{20000}{\sum_{\text{open classes}} \lambda_c + \sum_{\text{closed classes}} N_c/(N_c D_c + Z_c)}, \]

where \(D_c\) is the class's total demand at queueing stations and \(Z_c\) its demand at delay stations. For a closed class, \(N_c/(N_c D_c + Z_c)\) is its lower-bound cycle throughput, so the horizon is long enough for at least that many completions. If the computed horizon is above 1,000,000 ms, the default is capped at 1,000,000 ms and the run adds the note shown above. An explicit `-horizon` is never capped. With no `-warmup`, the simulator discards the first tenth of the horizon; an explicit `-warmup` replaces that default.

| Setting | Default | Meaning |
|---|---|---|
| `-reps` | 30 | independent replications |
| `-confidence` | 0.95 | two-sided confidence level |
| `-horizon` | about 20,000 completions, capped at 1,000,000 ms | run length in the spec's time unit |
| `-warmup` | one tenth of the horizon | initial period discarded |
| `-seed` | 1 | root seed for the replication seeds |

**How each measure is estimated.**

| Measure | Where | Estimator |
|---|---|---|
| `utilization` | each station with servers | time average of in-service tasks divided by the server count, sampled every millisecond after warm-up |
| `queue_len` | each station and class | time average of admitted tasks present, waiting and in service, sampled every millisecond after warm-up |
| `throughput` | each station and class | completions after warm-up divided by the measurement window |
| `response_time` | each station and class | mean sojourn of visits that arrive after warm-up and complete before the horizon |
| `blocking` | each station with a capacity | blocked attempts divided by all attempts after warm-up |
| `response_time` | network, open class | mean time from arrival to exit for tasks born after warm-up |
| `response_time` | network, closed class | \(N/X - Z\), using the class's measured cycle throughput at its reference station |
| `throughput` | network, open class | exits after warm-up divided by the measurement window |
| `throughput` | network, closed class | completions at the reference station after warm-up divided by the measurement window |

The measurement window is the horizon minus the warm-up. A visit that starts before warm-up and ends after it does not enter the station response time, although its completion can still enter the throughput count.

**The confidence interval.** Each replication starts from a seed derived from the root seed and runs independently. The reported value is the mean of the replication values, and the printed `±` is the half-width of the two-sided interval

\[ \bar X \pm t_{n-1,1-\alpha/2}\frac{s}{\sqrt{n}}, \]

where \(s\) is the sample standard deviation across replications, \(n\) is the replication count and \(t\) is Student's t quantile. The default is \(n = 30\) and \(\alpha = 0.05\). More replications narrow the interval; `-confidence` changes its level.

**Routing.** The model routes per processor, not per class. Classes that share a station must therefore have identical routing rows, or each class must have at most one possible destination or exit. If the rows differ and a class has two destinations, or an exit and a destination, the simulator refuses the station.

**Capacity.** A finite capacity drops tasks that arrive when the station is full. That is acceptable only when the station is open-only, or when it is closed-only and the capacity covers the whole closed population; a dropped task would otherwise shrink a closed population. A station visited by both open and closed classes is refused even if its capacity would hold every closed task, because the open traffic can fill it. A delay station's budget is the sum of the closed populations that visit it, plus 1,000,000 when an open class visits, which is effectively unbounded at normal loads.

`-reps`, `-confidence`, `-horizon`, `-warmup` and `-seed` are described in [the CLI reference](../../reference/cli/). For an exact answer when the model fits, use [bounds](../bounds/), [jackson](../jackson/), [mva](../mva/) or [ctmc](../ctmc/).

## Measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | each station with servers | busy fraction per server, all classes together |
| `throughput` | each station and class | visits completed per time unit |
| `queue_len` | each station and class | mean tasks present, waiting and in service |
| `response_time` | each station and class | mean time per visit |
| `blocking` | each station with a capacity | fraction of attempts lost |
| `response_time` | network, open class | mean time from arrival to exit |
| `response_time` | network, closed class | mean time per cycle excluding delay stations, \(N/X - Z\) |
| `throughput` | network, open class | exits per time unit |
| `throughput` | network, closed class | cycles per time unit at `ref_station` |

## Refusals

**Check refusals.**

| Refusal | Why | Try instead |
|---|---|---|
| `the simulator serves FCFS only, not ps` | The model processors are FIFO queues. | `jackson` for one-server PS, `ctmc` for one-server PS or priority |
| `a finite capacity can drop tasks from closed class job; the simulator cannot block and retry a closed population` | A closed population must keep all its tasks. | Use only open classes at that station, or remove the capacity; `ctmc` can hold a capacity on an open station |
| `classes at this station have different routing rows, and class "a" has more than one possible destination or an exit; the simulator routes per processor, not per class` | One processor has one routing rule. | Make the rows identical, give each class one destination or exit, or use `ctmc` |

**Errors from `Solve`.**

| Error | Why | Try instead |
|---|---|---|
| `simulate: Replications must be >= 0, got -1` | A negative replication count has no meaning. | Pass `-reps 0` or more |
| `simulate: Confidence must be in (0,1), got 1` | The level must be strictly between 0 and 1. | Use a value such as `0.95` |
| `simulate: Horizon must be finite and > 0, got -1` | The horizon must be a positive finite time. | Pass a positive horizon |
| `simulate: Horizon 0.0001: 0.0001 is below one simulated millisecond` | The converted horizon rounds below one clock tick. | Use a horizon of at least one millisecond |
| `simulate: Horizon 1e+30: 1e+30 is outside the simulated time range` | The converted horizon does not fit in the simulator's integer time. | Use a smaller horizon |
| `simulate: Warmup must be finite and >= 0, got -1` | Warm-up cannot be negative. | Pass zero or a positive warm-up |
| `simulate: Warmup 0.0001: 0.0001 is below one simulated millisecond` | The converted warm-up rounds below one clock tick. | Use zero or at least one millisecond |
| `simulate: Warmup 1e+30: 1e+30 is outside the simulated time range` | The converted warm-up does not fit in the simulator's integer time. | Use a smaller warm-up |
| `simulate: Warmup 2000000 ms must be below Horizon 1000000 ms` | Discarding the whole run leaves nothing to measure. | Lower the warm-up |
| `response_time lb/req: no completed visits after warm-up; increase Horizon` | A station had no visit that started and finished inside the measurement window. | Increase the horizon |
| `response_time /req: no completed arrivals after warm-up; increase Horizon` | An open class had no task born after warm-up and exit. | Increase the horizon |
| `response_time /job: no completions at ref station after warm-up; increase Horizon` | A closed class completed no cycle in the window. | Increase the horizon |
| `closed class has no ref station` | A closed-class measure needs a reference station. | Add `ref_station` |
| `unknown measure "..."` | The simulator asked for a measure name it does not estimate. | Report the spec that produced it |
| `station "q": ...` | The run could not compile a station's routing or service. | Fix the spec; `Check` normally catches routing first |
| `station "q" class "job": distribution mean ... is not finite and > 0` | A service mean is invalid. | Use a positive finite mean |
| `station "q" class "job": unknown distribution "..."` | The service distribution is not one the simulator samples. | Use a supported distribution |
| `class "job": source has no destination` | An open class has no source station. | Give the class a `source` row |
| `class "job" arrival: ...` | The arrival distribution could not be sampled. | Fix the arrival distribution |
| `class "job": closed class has no ref station` | A closed class has no reference station. | Add `ref_station` |
| `simulate: missing summary for ...` | An internal measure was not summarized. | Report the spec that produced it |

The rows that mention a station, class or value print the offending value. The compile rows report a `Resolved` value that `Resolve` normally rejects before the simulator runs. A failed replication is wrapped as `experiment: replication <index> (seed <seed>): <cause>`, where the cause is one of the rows above.

## References

- A. M. Law, *Simulation Modeling and Analysis*, 5th edition, McGraw-Hill, 2015.
