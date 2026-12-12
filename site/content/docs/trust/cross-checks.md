---
title: Cross-checks
weight: 1
---

`queuesim analyze` compares every pair of backend answers for the same station, class and measure, and a disagreement prints a `FLAG` line and exits with status 1. The rules differ for exact values, bounds and estimates.

## The rules

Each result has a kind: `exact`, `bound` or `estimate`. The comparator orders them exact, bound, estimate, so the same rule applies whichever backend ran first.

| Pair | Rule | Tolerance |
|---|---|---|
| exact and exact | equal within the relative tolerance | \(\tau = 10^{-6}\) by default |
| exact inside a bound | the exact value lies inside the bound interval | \(\tau\) at each finite endpoint |
| exact inside a confidence interval | the exact value lies inside \([Lo, Hi]\) | none |
| confidence interval overlapping a bound | the two intervals overlap | \(\tau\) at each finite endpoint |
| estimate and estimate | not compared | none |
| bound and bound | not compared | none |

For two exact values \(a\) and \(b\), the test is

\[ |a-b| \le \tau \max(1, |a|, |b|). \]

The floor of 1 means small values get an absolute tolerance of \(\tau\), not a relative one. For an exact value \(v\) and a bound \([L,H]\), the test is

\[ v \ge L - \tau \max(1, |L|), \qquad v \le H + \tau \max(1, |H|). \]

An infinite endpoint contributes no slack; an upper bound of \(+\infty\) only constrains \(v\) from below. An exact value inside a simulation confidence interval is compared exactly, with no tolerance, because the interval already carries the uncertainty.

A confidence interval \([L_c,H_c]\) overlaps a bound \([L_b,H_b]\) when

\[ H_c \ge L_b - \tau \max(1, |L_b|), \qquad L_c \le H_b + \tau \max(1, |H_b|). \]

Estimates are never compared with each other. Two simulations would only measure sampling noise, and two bounds would not test anything.

The comparison count is the number of measure pairs the rules actually cover. A backend that reports fewer measures, such as `bounds`, contributes fewer pairs. Duplicate measures do not exist within one result.

## Read a FLAG line

```text
FLAG q/job queue_len: jackson 4 vs simulate 0.645394 ±0.557033
```

The line names the station and class (`q/job`), then the measure. A network measure prints `network` in place of the station; a station-wide measure such as utilization or blocking has no class part. Each side is a backend name and its answer in the backend's own format:

- an exact value prints as one number;
- a bound prints as `[lo, hi]`, or as one number when its endpoints coincide, with `∞` for an unbounded end;
- an estimate prints as `value ±half-width`, where the half-width is \((Hi-Lo)/2\).

The order follows the backend order `bounds`, `jackson`, `mva`, `ctmc`, `simulate`. Numbers in the text report are rounded to six significant digits. A flag whose two sides look identical, such as `185.637 vs 185.637`, is a real difference in lower digits; `-json` carries the full values.

## A real flagged run

The spec is a single M/M/1 queue at 80% utilization.

{{< spec "validation/mm1-rho08" >}}

A 1,000 ms horizon with two replications gives the simulator only about five completions per replication. The confidence interval is too wide to locate the exact answer, and three comparisons miss.

```sh
queuesim analyze validation/testdata/mm1-rho08.json \
  -horizon 1000 -warmup 100 -reps 2 \
  -backends bounds,jackson,ctmc,simulate
```

```text
mm1-rho08  (times in ms)

station  class  measure        bounds (bound)  jackson (exact)  simulate (estimate)
q        all    utilization    0.8             0.8              0.540511 ±1.12817
q        job    throughput     -               0.008            0.005 ±0.00705889
q        job    queue_len      -               4                0.645394 ±0.557033
q        job    response_time  -               500              59.75 ±158.825
network  job    response_time  [100, ∞]        500              59.75 ±158.825
network  job    throughput     [0.008, 0.01]   0.008            0.005 ±0.00705889

cross-checks: 12 comparisons, 3 flagged
  FLAG q/job queue_len: jackson 4 vs simulate 0.645394 ±0.557033
  FLAG q/job response_time: jackson 500 vs simulate 59.75 ±158.825
  FLAG network/job response_time: jackson 500 vs simulate 59.75 ±158.825
```

The CTMC is listed under `not run` because an open station without a capacity needs truncation: `ctmc: refuses station q: open class "job" reaches it without a capacity; set Options.Truncation`.

The command exits with status 1 because there are flags. The utilization comparison is not flagged: its interval is wide enough to contain 0.8. The throughput interval also contains 0.008. The three flagged intervals do not contain the exact values. Lengthening the horizon is the fix here. The validation suite runs this case with a 1,000,000 ms horizon and 30 replications.

A clean run exits 0:

```sh
queuesim analyze examples/specs/web-tier.json \
  -backends bounds,jackson,ctmc -truncation 30
```

```text
cross-checks: 24 comparisons, 0 flagged
```

## `-tol`

`-tol` changes the relative tolerance \(\tau\). The default is \(10^{-6}\). Passing `0` restores the default. It applies to exact-exact comparisons, the two edges of an exact-inside-bound comparison, and the overlap of a bound with a confidence interval. It never widens a simulation confidence interval.

The knob is for numerical noise, not for model error. In this run the CTMC truncates at 15 tasks per station and leaves \(2.0299 \times 10^{-7}\) probability mass at the boundary:

```sh
queuesim analyze examples/specs/web-tier.json \
  -backends jackson,ctmc -truncation 15
```

```text
cross-checks: 14 comparisons, 3 flagged
  FLAG db/req queue_len: jackson 0.595745 vs ctmc 0.595741
  FLAG db/req response_time: jackson 31.9149 vs ctmc 31.9147
  FLAG network/req response_time: jackson 185.637 vs ctmc 185.637
note (ctmc): truncation boundary: mass at the truncation boundary = 2.0299e-07 (probability any truncated station is full)
```

With `-tol 1e-5` the same three comparisons pass:

```sh
queuesim analyze examples/specs/web-tier.json \
  -backends jackson,ctmc -truncation 15 -tol 1e-5
```

```text
cross-checks: 14 comparisons, 0 flagged
```

The better fix is more truncation. At `-truncation 20` the same comparison passes at the default tolerance, with boundary mass \(1.47115 \times 10^{-9}\). A tolerance wider than the accuracy you need will hide real disagreements; use it only when the difference is below the precision that matters for your model.

## What a flag does not mean

A flag is not proof that a backend is wrong. It says two answers disagreed under the rules above. A simulation flag can be a chance miss, a too-short horizon or a truncated model. An exact-exact flag can be truncation error or a numerical tolerance that is tighter than the computation. The next page explains the chance part; [Known limits](../../trust/limits/) lists the model restrictions that produce real disagreement.
