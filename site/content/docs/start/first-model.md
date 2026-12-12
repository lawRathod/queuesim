---
title: Your first model
weight: 2
---

This page writes a three-tier web service as a spec, solves it with every backend, and reads the result. It takes about five minutes.

## The system

Requests arrive at a load balancer `lb` at 8 per second. The balancer forwards each one to an application tier `app` with 4 servers. After each visit to `app`, a request goes to the database `db` with probability 0.7 and leaves with probability 0.3. After `db` it returns to `app`. Service times are exponential with means 10 ms, 30 ms and 20 ms.

## The spec

{{< spec "examples/web-tier" >}}

Most numbers can be a literal or a `"$name"` reference to `parameters`; the Erlang `k` and `priority` values must be literal integers. The time unit is milliseconds, so the arrival rate 0.008 per ms is 8 per second. Routing is a probability row for each place a request can be: `source` is where arrivals enter, and `sink` is leaving the network. [The spec reference](../../specs/) covers every field.

## Solve it

```sh
queuesim analyze examples/specs/web-tier.json -truncation 30
```

```text
web-tier  (times in ms)

station  class  measure        bounds (bound)      jackson (exact)  ctmc (exact)  simulate (estimate)
lb       all    utilization    0.08                0.08             0.08          0.0801431 ±0.000541576
lb       req    throughput     -                   0.008            0.008         0.00800656 ±4.50779e-05
lb       req    queue_len      -                   0.0869565        0.0869565     0.0870393 ±0.000657234
lb       req    response_time  -                   10.8696          10.8696       10.8262 ±0.0515198
app      all    utilization    0.2                 0.2              0.2           0.200649 ±0.00129589
app      req    throughput     -                   0.0266667        0.0266667     0.0267214 ±0.000160625
app      req    queue_len      -                   0.802395         0.802395      0.804925 ±0.00531897
app      req    response_time  -                   30.0898          30.0898       30.1365 ±0.0800881
db       all    utilization    0.373333            0.373333         0.373333      0.37442 ±0.0027875
db       req    throughput     -                   0.0186667        0.0186667     0.0187151 ±0.000126473
db       req    queue_len      -                   0.595745         0.595745      0.598905 ±0.00871565
db       req    response_time  -                   31.9149          31.9149       31.9836 ±0.293025
network  req    response_time  [156.667, ∞]        185.637          185.637       186.15 ±1.12807
network  req    throughput     [0.008, 0.0214286]  0.008            0.008         0.00800633 ±4.51103e-05

cross-checks: 57 comparisons, 0 flagged
note (ctmc): truncation boundary: mass at the truncation boundary = 7.73942e-14 (probability any truncated station is full)
note (simulate): default horizon capped at 1000000 ms, about 8000 completions at the reference point instead of 20000; set Horizon for tighter intervals

not run:
  mva: class req: mva needs every class closed
```

The run takes about 15 seconds, almost all of it simulation.

## Read the result

- **Each column is one backend.** `bounds` gives intervals, `jackson` and `ctmc` give exact values, and `simulate` gives a mean and the half-width of its 95% confidence interval.
- **The exact backends agree, and the simulation agrees with them.** The mean response time is 185.637 ms, and the simulated 186.15 ± 1.13 ms contains it. The bounds say no request can take less than 156.667 ms, and throughput can't pass 0.0214 per ms (21.4 per second) before `db` saturates.
- **`cross-checks: 57 comparisons, 0 flagged` is the summary to look for.** Every pair of answers for the same measure was compared, and none disagreed. When one does, a `FLAG` line names the measure and both values, and the command exits with status 1. [Cross-checks](../../trust/cross-checks/) explains the rules.
- **`mva` didn't run, and it says why.** MVA solves closed networks, and this one is open. A backend that can't handle a model always names the station or class that stops it.
- **`-truncation 30` lets the CTMC run.** An open network has infinitely many states, so the CTMC caps each station at 30 tasks and reports the probability it cut off, here 7.7 × 10⁻¹⁴.

## Ask a what-if question

Override any parameter with `-set`. At 20 requests per second, the database is 93% busy:

```sh
queuesim analyze examples/specs/web-tier.json -set rate=0.02 -backends bounds,jackson
```

```text
db       all    utilization    0.933333           0.933333
db       req    queue_len      -                  14
db       req    response_time  -                  300
network  req    response_time  [156.667, ∞]       821.196
```

Response time grows from 186 ms to 821 ms for a 2.5 times increase in load. `-backends` picked the two instant backends, so the answer came back in milliseconds.

## Next

- [The spec reference](../../specs/) for every field.
- [Which backend answers my model](../../backends/) before you write a larger one.
- [Known limits](../../trust/limits/) before you rely on a number.
