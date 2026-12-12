---
title: Confidence
weight: 2
---

A simulation answer is a mean over independent replications with a two-sided confidence interval. At the default 95% level, about one exact-against-simulation comparison in twenty will miss by chance alone, so a `FLAG` from the simulator is a question to investigate, not automatically a bug.

## Where one in twenty comes from

Each interval is built to contain the true mean in 95% of repeated experiments. That statement is per interval, not per report. If a run compares an exact value with a simulated interval, the comparison has a 5% chance of missing even when the simulator is correct.

The report makes many such comparisons. A one-station M/M/1 spec with `bounds`, `jackson`, `ctmc` and `simulate`, with `-truncation` so the CTMC runs, makes 27 comparisons in total, 12 of them exact against simulation. A four-station `web-tier` spec run the same way makes 57 in total, 28 of them exact against simulation. On the assumption that misses are independent, the chance of at least one exact-against-simulation miss is

\[ 1 - 0.95^n, \]

where \(n\) is the number of such comparisons:

| Exact-against-simulation comparisons | Chance of at least one miss at 0.95 | At 0.999 |
|---|---|---|
| 12 | 46% | 1.2% |
| 28 | 76% | 2.8% |

The independence assumption is not exact. Several measures come from the same replications, so a busy period that raises queue length also raises response time. The arithmetic still shows why a clean report matters: at 95%, one or two flags in a large report are ordinary.

The validation suite uses 0.999 for this reason. It runs 14 cases and 392 comparisons in total, many of them exact against simulation, and it needs the chance of a spurious flag to be small enough that a failure points at a real change.

## `-confidence`

`-confidence` sets the requested level for every simulated interval. The default is 0.95; passing 0 also selects 0.95. The value must be strictly between 0 and 1. For example, `-confidence 1` makes the simulator refuse with `simulate: Confidence must be in (0,1), got 1`, and the report lists the simulator under `not run`.

The implementation does not build a t interval for every level. It uses a small t table with 95% and 99% columns: levels at or below 99% use the 95% column, and levels above 99% use the normal critical value. In practice, 0.90, 0.95, 0.98 and 0.99 all gave the same half-width on the same five-replication run, while 0.9901 was narrower and 0.999 was wider:

| `-confidence` | Response-time half-width |
|---|---|
| 0.95 | 121.237 |
| 0.99 | 121.237 |
| 0.9901 | 112.647 |
| 0.999 | 143.708 |

The lesson is to check the interval you get rather than assuming that a higher level is always wider. Values at or below 99% use the 95% column. Above 99% the normal level is used, and the result can be narrower than at 0.99 because the normal critical value can be smaller than the 99% t value.

Raising the level to 0.999 reduces false flags when the interval genuinely widens, but it also reduces the power to detect a real disagreement. It does not make a biased simulator correct; a wider interval can contain an exact value that a short run missed badly. The validation suite uses 0.999, which takes the normal critical value, because it makes many exact-against-simulation comparisons.

## Length or more replications

Use `-horizon` when the run is too short to sample the behaviour you care about. Use `-reps` when the run is long enough but the interval is too wide.

| Symptom | Change |
|---|---|
| The mean is stable and the interval is wide | add `-reps`; width falls with \(1/\sqrt{n}\) |
| The mean still trends at the end of the run | lengthen `-horizon` and `-warmup` |
| Utilization is near 1 and busy periods are rare | lengthen `-horizon`; short replications all miss the long busy period |
| A simulated interval is centred far from the exact value | investigate the model or horizon; more replications will only tighten the wrong answer |
| The simulator reports `no completed visits after warm-up; increase Horizon` | lengthen `-horizon` |

Replications are independent runs from seeds derived from `-seed`. Adding them narrows the interval around the replication mean, but every replication shares the same model and the same horizon. A finite-window bias remains in every one of them, so adding replications cannot remove it. A longer horizon also gives the warm-up more time to discard the transient.

The default horizon targets about 20,000 completions at the reference point and is capped at 1,000,000 ms. The default warm-up is one tenth of the horizon. If the cap applies, the report says so and gives the completion count it actually reached. Raise `-horizon` explicitly when you need a tighter interval than the cap allows.

## A practical rule

Start with the defaults. If a run reports one flag among many comparisons and the simulated interval is close to the exact value, rerun with more replications or a higher confidence before treating it as a defect. If the interval is far away, or the same measure flags in every run, change the horizon or the model. The [cross-check rules](../cross-checks/) define exactly what “close” means, and [Known limits](../../trust/limits/) lists the model restrictions that produce real disagreement.
