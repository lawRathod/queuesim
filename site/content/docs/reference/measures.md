---
title: Measures
weight: 2
---

Every backend reports the same five measures on the stations and classes it can see: `utilization`, `throughput`, `queue_len`, `response_time` and `blocking`. The measure name says what is counted; the backend's kind says how much to trust the number.

## The measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | station, all classes | Busy fraction per server. A four-server station with three servers busy has utilization 0.75. Delay stations (`servers: 0`) report no utilization. |
| `throughput` | station and class, or network and class | Completions per time unit. At a station it counts that class's completions. At the network it counts exits for an open class, or cycles at the reference station for a closed class. |
| `queue_len` | station and class | Mean tasks at the station, waiting plus in service. It is a station measure; the network does not report one. |
| `response_time` | station and class, or network and class | At a station, mean time per visit, including waiting and service. At the network, end-to-end time for an open class, or time per cycle excluding delay stations for a closed class. |
| `blocking` | station, all classes | Fraction of arrival attempts refused because a finite-capacity station was full. |

The network response time for a closed class is the interactive response time law

\[ R = \frac{N}{X} - Z, \]

where \(N\) is the class population, \(X\) is its cycle throughput at the reference station, and \(Z\) is its total demand at delay stations. The network throughput for a closed class is \(X\). For an open class, the network throughput is its exit rate and the network response time is the mean time from arrival to exit.

A station response time is per visit, not per cycle. A job that visits a station three times has three visits, and the station response time is the mean of one of them. Multiply by the visit count to get that station's contribution to a cycle.

Utilization is always station-wide; it has no class. Blocking is also station-wide. Throughput, queue length and response time are reported per class for every class that visits the station.

## Kinds and intervals

Each result has a kind and each measure has three numbers, `Value`, `Lo` and `Hi`.

| Kind | `Value` | `Lo` | `Hi` | Text format |
|---|---|---|---|---|
| `exact` | the exact value | same as `Value` | same as `Value` | `200` |
| `bound` | repeats `Lo` | lower endpoint | upper endpoint, possibly \(+\infty\) | `[100, ∞]` |
| `estimate` | replication mean | lower confidence limit | upper confidence limit | `507.141 ±121.237` |

For a bound, read `Lo` and `Hi`; `Value` is only a convenience that repeats the lower end. A bound whose endpoints coincide, such as the exact utilization that `bounds` can compute, prints as one number but its kind is still `bound`. For an estimate, `Value` is the mean and `Lo` and `Hi` are the two-sided confidence interval; the text half-width is \((Hi-Lo)/2\).

An unbounded interval end is \(+\infty\) in the text table and `null` in JSON. JSON cannot hold infinities, so the encoder writes `null` for an infinite `lo` or `hi`.

## The text report

`queuesim analyze` prints one row per station, class and measure, with one column per backend that solved the spec. The header gives the spec name and its time unit; all times and rates use that unit.

```text
db       all    utilization    0.373333            0.373333
db       req    queue_len      -                   0.595745
network  req    response_time  [156.667, ∞]        185.637
```

A dash means that backend did not report that measure. Numbers are rounded to six significant digits. The `±` value is a confidence half-width, not a standard deviation. A `[lo, hi]` is a bound interval. Exact values print as a single number.

## The JSON report

`-json` prints the full report. This is the CTMC result for `examples/specs/mm1k.json`, a finite-capacity M/M/1 queue:

```json
{
  "spec": "mm1k",
  "time_unit": "ms",
  "parameters": {
    "k": 5,
    "rate": 0.008
  },
  "results": [
    {
      "backend": "ctmc",
      "kind": "exact",
      "measures": [
        {
          "station": "q",
          "name": "utilization",
          "value": 0.7289444010982561,
          "lo": 0.7289444010982561,
          "hi": 0.7289444010982561
        },
        {
          "station": "q",
          "class": "job",
          "name": "throughput",
          "value": 0.007289444010982561,
          "lo": 0.007289444010982561,
          "hi": 0.007289444010982561
        },
        {
          "station": "q",
          "class": "job",
          "name": "queue_len",
          "value": 1.8683320323789845,
          "lo": 1.8683320323789845,
          "hi": 1.8683320323789845
        },
        {
          "station": "q",
          "class": "job",
          "name": "response_time",
          "value": 256.30652071187905,
          "lo": 256.30652071187905,
          "hi": 256.30652071187905
        },
        {
          "station": "q",
          "name": "blocking",
          "value": 0.08881949866432207,
          "lo": 0.08881949866432207,
          "hi": 0.08881949866432207
        },
        {
          "class": "job",
          "name": "response_time",
          "value": 256.30652071187905,
          "lo": 256.30652071187905,
          "hi": 256.30652071187905
        },
        {
          "class": "job",
          "name": "throughput",
          "value": 0.007289444010982561,
          "lo": 0.007289444010982561,
          "hi": 0.007289444010982561
        }
      ]
    }
  ],
  "comparisons": 0,
  "flags": []
}
```

The top-level fields are:

| Field | Meaning |
|---|---|
| `spec` | The spec's `name`. |
| `time_unit` | `"ms"` or `"s"`; all times and rates use it. |
| `parameters` | Effective parameter values after `-set`, with names sorted. |
| `results` | One object per backend that solved the spec, in backend order. |
| `skipped` | Backends that refused or failed. Omitted when empty. |
| `comparisons` | Number of measure pairs the cross-check compared. |
| `flags` | Every disagreement. Always present, empty when none. |

Each result has `backend`, `kind`, `measures` and an optional `notes` array. A note carries a caveat, such as CTMC truncation mass or a service mean below the simulator's 10 ms clock.

A measure has `station`, `class`, `name`, `value`, `lo` and `hi`. `station` is omitted for a network measure; `class` is omitted for a station-wide measure such as utilization or blocking. These two omissions are why the JSON report can show a network response time without a station key.

A skipped backend looks like this:

```json
{
  "backend": "ctmc",
  "error": "ctmc: refuses station q: open class \"job\" reaches it without a capacity; set Options.Truncation"
}
```

```json
{
  "backend": "simulate",
  "refusals": [
    {"Element": "station q", "Reason": "the simulator serves FCFS only, not ps"}
  ]
}
```

A refusal instead of an error uses `refusals`, an array of objects with `Element` and `Reason`. The status field is omitted when empty, so a backend either has `error` or `refusals`. When no backend solves the spec, `results` is `null`.

A flag has `station`, `class`, `measure`, and two sides under `a` and `b`. Each side is a result-shaped object with `backend`, `kind` and a one-measure `measures` array. This is the JSON form of the first flag from the flagged run on the [cross-checks page](../../trust/cross-checks/):

```json
{
  "station": "q",
  "class": "job",
  "measure": "queue_len",
  "a": {
    "backend": "jackson",
    "kind": "exact",
    "measures": [
      {
        "station": "q",
        "class": "job",
        "name": "queue_len",
        "value": 4.000000000000002,
        "lo": 4.000000000000002,
        "hi": 4.000000000000002
      }
    ]
  },
  "b": {
    "backend": "simulate",
    "kind": "estimate",
    "measures": [
      {
        "station": "q",
        "class": "job",
        "name": "queue_len",
        "value": 0.6453940066592674,
        "lo": 0.08836071032186377,
        "hi": 1.202427302996671
      }
    ]
  }
}
```

The exact side is `4.000000000000002`, not `4`. The text report would print `4` and `0.645394 ±0.557033`, which is why the JSON is the place to look when two printed values seem identical.

## Reading a bound

The bounds backend reports exact utilization for an open network and two network measures per class. For an open class, network response time is at least the sum of the class's demands, and network throughput is between its arrival rate and the rate at which the busiest station saturates. For a single closed class, the bounds are the asymptotic bounds from the population and demands. A bound with a finite upper end narrows as the model approaches saturation; an unbounded end means the bound alone cannot rule out a long response time.

The [backend pages](../../backends/) give the formulas each backend uses. [Cross-checks](../../trust/cross-checks/) explains how bounds, exact values and estimates are compared.
