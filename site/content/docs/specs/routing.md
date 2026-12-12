---
title: Routing
weight: 4
---

Routing is one probability row per place a task can be: `source`, each station it can reach, and `sink`. Resolve solves each class's traffic equations and refuses any row that does not sum to 1 after parameter substitution.

## Rows

| Key | Meaning |
|---|---|
| `source` | Where arriving tasks enter. Only an open class has this row. |
| a station name | Where tasks go after that station. Every station that receives traffic needs one. |
| `sink` | Leaving the network. Only an open class may route here, and `sink` has no outgoing row. |

The top-level `routing` object is keyed by class name. Each class's object maps a from-node to an object of to-node and probability. A probability is a `Num` in \([0,1]\). After substitution, every row must sum to 1 within \(10^{-9}\).

The rules Resolve enforces:

- An open class needs a `source` row. A closed class has no `source` row and never reaches `sink`.
- Nothing routes to `source`, and `source` cannot route straight to `sink`.
- A station that receives traffic from `source` or another station must have a row for that class.
- A station with a row for a class must have a service distribution for that class there.
- A closed class's `ref_station` must have a row.
- Every station a task can reach must be able to reach `sink` (open) or `ref_station` (closed).

## Open classes

An open class has an `arrival` distribution. Its `source` row gives the probability that an arrival enters each station; the row must sum to 1. Every visit eventually leaves through `sink`.

The feedback example sends each job to `q`, then back to `q` with probability `feedback` or out with probability 0.5:

{{< spec "validation/mm1-feedback" >}}

With `feedback` at 0.5, the visit ratio at `q` solves \(v_q = 1 + 0.5 v_q\), so \(v_q = 2\): each arrival makes two visits on average. The end-to-end response time is the visit ratio times the per-visit response time.

## Closed classes

A closed class has a `population` and a `ref_station`. Its rows form cycles that start and end at `ref_station`; there is no `source` and no `sink`. The central-server example has one closed class and a delay station at `term`:

{{< spec "examples/central-server" >}}

The reference station is `term`. With `v_term = 1`, the rows give \(v_{cpu} = v_{term} + v_{disk1} + v_{disk2}\), \(v_{disk1} = 0.6 v_{cpu}\) and \(v_{disk2} = 0.3 v_{cpu}\), so the visit ratios are 1, 10, 6 and 3 per cycle. Throughput and response time for the class are measured per visit to `term`.

## Traffic equations

For an open class, let \(a_j\) be the probability that an arrival enters station \(j\), and \(P_{ij}\) the probability that a task leaving station \(i\) goes to station \(j\). The visit ratio \(v_j\), meaning visits per arrival, solves

\[
v_j = a_j + \sum_i v_i P_{ij}.
\]

Resolve writes this as \((I-P^{\mathsf T})v=a\) and solves the linear system. For a closed class the source term is absent, and the reference station is fixed:

\[
v_j = \sum_i v_i P_{ij} \quad (j \ne \text{ref}),
\qquad v_{\text{ref}} = 1.
\]

The resulting visit ratio counts visits per cycle, meaning per visit to `ref_station`. A backend then uses the demand \(D_{cs}=v_{cs}\bar S_{cs}\), where \(\bar S_{cs}\) is the mean service time at the station.

Resolve refuses a class whose tasks can reach a station that cannot reach `sink` or `ref_station`, and it refuses a singular traffic system: `class "job": traffic equations are singular`. A missing or inconsistent row usually fails earlier with a named station.

## Rows and parameters

A row may mix literals and `"$name"` references. Resolve substitutes first and checks the sum afterward, so an override that changes one cell without changing the others can break a row that was valid in the file:

```sh
queuesim analyze validation/testdata/mm1-feedback.json \
  -set feedback=0.6 -backends bounds,jackson
```

```text
queuesim: spec: invalid:
  class "job" routing from "q": probabilities sum to 1.1, want 1
```

The row is `{"q": "$feedback", "sink": 0.5}`. At `feedback=0.5` it sums to 1; at 0.6 it sums to 1.1. The literal cannot be overridden, so no `-set` can repair this row. Fix it by editing the literal, or by turning every cell into a parameter and setting all of them together, for example `{"q": "$feedback", "sink": "$leave"}` with `-set feedback=0.6,leave=0.4`.

A row of all literals cannot be swept with `-set` at all. A row of all parameters can, but you must set the cells so they still sum to 1. [Parameters](../parameters/) shows a sweep that changes an arrival rate and leaves routing alone.
