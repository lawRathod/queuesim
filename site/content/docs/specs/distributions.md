---
title: Distributions
weight: 2
---

A distribution gives a service time or an interarrival time by kind, a scale and a shape. Resolve reduces every kind to a mean \(\bar S\) and a squared coefficient of variation \(\mathrm{SCV}\), so a backend that needs only moments never looks at the kind.

## Kinds

| `dist` | Fields | Mean | SCV | Constraints |
|---|---|---|---|---|
| `exp` | exactly one of `mean` and `rate` | \(\bar S\) | 1 | Exponential. The default choice for a Markov model. |
| `det` | exactly one of `mean` and `rate` | \(\bar S\) | 0 | Deterministic. Every task takes \(\bar S\). |
| `erlang` | exactly one of `mean` and `rate`, plus `k` | \(\bar S\) | \(1/k\) | `k` is a whole number of phases, \(k \ge 1\). |
| `hyperexp` | exactly one of `mean` and `rate`, plus `scv` | \(\bar S\) | the given `scv` | `scv` must be greater than 1. |
| `uniform` | `min` and `max` | \((a+b)/2\) | \(\dfrac{(b-a)^2}{12\,\bar S^2}\) | \(0 \le a < b\). No `mean` or `rate`. |
| `lognormal` | exactly one of `mean` and `rate`, plus `scv` | \(\bar S\) | the given `scv` | `scv` must be greater than 0. |

For a non-uniform kind, Resolve requires exactly one of `mean` and `rate`, and the value must be greater than 0. `rate` is \(1/\bar S\), in reciprocal time units. For `uniform`, Resolve requires both bounds and rejects `mean` or `rate`.

`k` is a JSON integer. `scv` is dimensionless. `min` and `max` use the spec's time unit. A field that a kind does not take must be absent. `k` is the exception: its zero value means absent, so `k: 0` is the same as omitting it. A nonzero `k` outside `erlang` is an error, and `scv` outside `hyperexp` and `lognormal` is an error even when its value is 0.

## Moments

The squared coefficient of variation is

\[
\mathrm{SCV}(X)=\frac{\operatorname{Var}(X)}{\mathbb E[X]^2}.
\]

Resolve sets these values directly:

| Kind | Mean | SCV |
|---|---|---|
| `exp` | the given mean, or \(1/\text{rate}\) | 1 |
| `det` | the given mean, or \(1/\text{rate}\) | 0 |
| `erlang` | the given mean, or \(1/\text{rate}\) | \(1/k\) |
| `hyperexp` | the given mean, or \(1/\text{rate}\) | the given `scv`, greater than 1 |
| `uniform` | \((a+b)/2\) | \(\dfrac{(b-a)^2}{12\,\bar S^2}\) |
| `lognormal` | the given mean, or \(1/\text{rate}\) | the given `scv`, greater than 0 |

For `uniform`, the variance is \((b-a)^2/12\), which gives the SCV above. For `hyperexp`, the mean and SCV are exact moments; the CTMC and the simulator fit a two-phase hyperexponential with balanced means,

\[
p_1=\frac{1+\sqrt{(\mathrm{SCV}-1)/(\mathrm{SCV}+1)}}{2},
\qquad
r_1=\frac{2p_1}{\bar S},\quad r_2=\frac{2(1-p_1)}{\bar S},
\]

where phase 1 has probability \(p_1\) and rate \(r_1\). For `lognormal`, the simulator uses \(\sigma^2=\ln(1+\mathrm{SCV})\) and \(\mu=\ln(\bar S)-\sigma^2/2\). Resolve computes the mean and SCV for every kind; it also keeps `k`, `min` and `max` for backends that sample the distribution.

## Which backends accept each kind

This table is about service distributions. A backend can still refuse the station for another reason, such as its discipline or capacity; [Disciplines](../disciplines/) covers those checks.

| Kind | `bounds` | `jackson` | `mva` | `ctmc` | `simulate` |
|---|---|---|---|---|---|
| `exp` | yes, mean only | yes at FCFS, PS and delay | yes at FCFS, PS and delay | yes | yes |
| `det` | yes, mean only | PS and delay only | PS and delay only | no | yes |
| `erlang` | yes, mean only | PS and delay only | PS and delay only | yes | yes |
| `hyperexp` | yes, mean only | PS and delay only | PS and delay only | yes | yes |
| `uniform` | yes, mean only | PS and delay only | PS and delay only | no | yes |
| `lognormal` | yes, mean only | PS and delay only | PS and delay only | no | yes |

At FCFS, `jackson` and `mva` also require exponential service with the same mean for every class served there (the BCMP condition). At a delay station (`servers: 0`) they take any kind. `ctmc` takes `exp`, `erlang` and `hyperexp` at FCFS, PS and delay stations; with `priority` it takes only `exp`. `simulate` serves FCFS only and accepts every kind, but it steps in whole milliseconds and reports a note when a service mean is below its 10 ms clock.

"Mean only" means the backend accepts the spec and its answer depends only on the mean service time, not on the shape. That is why `bounds` can accept a deterministic or lognormal service and still return a valid bound.

## Arrival distributions

`arrival` is a `Dist` too, and its mean is the mean interarrival time. Its rate is the arrival rate.

| Arrival kind | `bounds` | `jackson` | `ctmc` | `simulate` |
|---|---|---|---|---|
| `exp` | yes | yes | yes | yes |
| `det`, `erlang`, `hyperexp`, `uniform`, `lognormal` | yes, mean only | no | no | yes |

`jackson` and `ctmc` require Poisson arrivals, so an arrival distribution must be `exp`; their refusal names the kind, such as `jackson needs Poisson (exp) arrivals, not det`. `mva` reads no arrival distribution because every class it solves is closed. `simulate` accepts a renewal process with any of these kinds.

The exact messages for a bad distribution field are on the [errors](../errors/) page.
