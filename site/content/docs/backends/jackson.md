---
title: jackson
weight: 2
---

`jackson` solves an open product-form network exactly. It covers M/M/c queues through Erlang C, single-server processor sharing, delay stations and several classes, and it splits a station's mean queue length across classes by each class's share of the offered load.

## What it accepts

- Every class is open, with a Poisson (`exp`) arrival process.
- **FCFS stations** with any server count. Every class that visits the station must have exponential service with the same mean.
- **PS stations** with one server and any service distribution, including different distributions and means per class.
- **Delay stations** (`servers: 0`) with any service distribution.
- Any routing rows, as long as each class's row sums to 1. Classes may share a station while following different routes.
- No finite capacity.

## Example

Two classes share a two-server CPU, a PS disk and a delay station that stands for the client side. Class `a` arrives at 4 per second and class `b` at 2 per second. At the CPU both have exponential service with mean 100 ms. At the disk, `a` has lognormal service with mean 20 ms and SCV 2, and `b` has exponential service with mean 40 ms.

{{< spec "examples/backend-jackson" >}}

```sh
queuesim analyze examples/specs/backend-jackson.json -backends bounds,jackson
```

```text
backend-jackson  (times in ms)

station  class  measure        bounds (bound)       jackson (exact)
cpu      all    utilization    0.425339             0.425339
cpu      a      throughput     -                    0.00615385
cpu      a      queue_len      -                    0.751306
cpu      a      response_time  -                    122.087
cpu      b      throughput     -                    0.00235294
cpu      b      queue_len      -                    0.287264
cpu      b      response_time  -                    122.087
io       all    utilization    0.114389             0.114389
io       a      throughput     -                    0.00430769
io       a      queue_len      -                    0.0972818
io       a      response_time  -                    22.5833
io       b      throughput     -                    0.000705882
io       b      queue_len      -                    0.0318823
io       b      response_time  -                    45.1666
net      a      throughput     -                    0.00184615
net      a      queue_len      -                    0.00923077
net      a      response_time  -                    5
net      b      throughput     -                    0.00164706
net      b      queue_len      -                    0.0164706
net      b      response_time  -                    10
network  a      response_time  [177.692, ∞]         214.455
network  a      throughput     [0.004, 0.00940426]  0.004
network  b      response_time  [140, ∞]             167.808
network  b      throughput     [0.002, 0.00470213]  0.002

cross-checks: 6 comparisons, 0 flagged
```

The CPU carries offered load \(0.615385 + 0.235294 = 0.850678\) Erlangs over two servers, so its utilization is \(0.425339\). Class `a` supplies 72.3% of the load, so it owns 72.3% of the mean queue length: \(0.751306\) of the total \(1.03857\). Both classes have the same 122.087 ms mean visit time because their CPU service means are equal.

At the PS disk, class `a` has mean 20 ms and class `b` 40 ms. The total load is \(0.114389\), so the two mean visit times are \(20/(1-0.114389) = 22.5833\) ms and \(40/(1-0.114389) = 45.1666\) ms. The queue lengths split by load share, not by arrival rate: `a` contributes 75.3% of the load and therefore 75.3% of the queue length. At the delay station each class simply has \(L = \lambda D\) and a visit time equal to its service mean.

The network response time adds each class's visits: \(1.53846 \times 122.087 + 1.07692 \times 22.5833 + 0.461538 \times 5 = 214.455\) ms for `a`. The network throughput is the class arrival rate, because every arrival eventually exits.

## Method

The traffic equations give the visits and the offered load at each station:

\[ v_{cs} = p_{c,\text{source},s} + \sum_t v_{ct} p_{c,t,s}, \qquad D_{cs} = v_{cs} m_{cs}, \qquad a_s = \sum_c \lambda_c D_{cs}. \]

Here \(m_{cs}\) is class \(c\)'s mean service time at station \(s\), and \(a_s\) is the total offered load in Erlangs.

An FCFS station is an M/M/c queue at rate \(\lambda_s = \sum_c \lambda_c v_{cs}\) and mean service time \(m_s\), the common mean every class must have. With offered load \(a_s\), Erlang C gives the probability that an arrival waits:

\[ B_0 = 1, \qquad B_k = \frac{a_s B_{k-1}}{k + a_s B_{k-1}}, \qquad C(c,a_s) = \frac{c B_c}{c - a_s(1-B_c)}. \]

The mean number at the station, including service, is

\[ L_s = a_s + C(c,a_s)\frac{a_s}{c-a_s}, \]

the utilization is \(a_s/c\), and the mean time per visit is \(R_s = m_s L_s/a_s\). The code evaluates the Erlang B recurrence, which stays bounded for large server counts.

A PS station with one server has

\[ L_s = \frac{a_s}{1-a_s}, \qquad U_s = a_s, \qquad R_{cs} = \frac{m_{cs}}{1-a_s}. \]

The class visit times differ when their service means differ, even though they share the same load. A delay station has \(L_{cs} = \lambda_c D_{cs}\) and \(R_{cs} = m_{cs}\).

At every station the class queue length is the station queue length times the class's share of the offered load:

\[ L_{cs} = L_s \frac{a_{cs}}{a_s}, \qquad a_{cs} = \lambda_c D_{cs}. \]

This split is exact for the mean. It does not give the distribution of the class queue length. Network measures follow by summing visits:

\[ R_c = \sum_s v_{cs} R_{cs}, \qquad X_c = \lambda_c. \]

The product form is Jackson's theorem for a single class and the BCMP extension for several classes and the PS and delay cases.

For a closed product-form network use [mva](../mva/); for a finite capacity, priority or non-exponential FCFS service use [ctmc](../ctmc/) or [simulate](../simulate/).

## Measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | each station with servers | busy fraction per server, all classes together, \(a_s/c\) |
| `throughput` | each station and class | visits per time unit, \(\lambda_c v_{cs}\) |
| `queue_len` | each station and class | mean tasks present, waiting and in service, \(L_{cs}\) |
| `response_time` | each station and class | mean time per visit, \(L_{cs}/(\lambda_c v_{cs})\) |
| `response_time` | network, per class | time from arrival to exit, \(\sum_s v_{cs} R_{cs}\) |
| `throughput` | network, per class | arrivals that exit per time unit, \(\lambda_c\) |

Delay stations report no utilization row.

## Refusals

| Refusal | Why | Try instead |
|---|---|---|
| `jackson's product form needs every class open` | Jackson's theorem is for open arrivals; a fixed population changes the state space. | `mva` for a product-form closed network, `ctmc` or `simulate` |
| `jackson needs Poisson (exp) arrivals, not erlang` | The product form assumes Poisson arrivals. A renewal arrival process is outside it. | `simulate`, or `ctmc` for small models with Poisson arrivals only |
| `jackson does not handle a finite capacity` | A finite capacity makes the queue length distribution non-product-form and adds losses. | `ctmc` for a small model, `simulate` |
| `FCFS needs a service distribution for class req` | Every class that visits an FCFS station needs a service time. `Resolve` normally reports this first. | Add the service entry; see [spec errors](../../specs/errors/) |
| `FCFS needs exponential service with the same mean for every class (BCMP)` | An FCFS station is product-form only in the M/M/c case: exponential service with one mean for all classes. | `ctmc` for small models, `simulate` |
| `PS needs one server (or servers 0 for a delay station)` | Multi-server PS is not part of the product form this backend implements. | `bounds` for a utilization bound; no exact backend solves multi-server PS |
| `jackson does not support the priority discipline (want fcfs, ps or a delay station)` | Priority scheduling breaks product form. | `ctmc` for one server and exponential service |
| `station "q": PS load 1 is at or above 1` | A PS station at load 1 or more has no stationary distribution. | Lower the arrival rate or the service mean |
| `station "q": load 2 is at or above 1 servers` | An FCFS station at or above its server count has no stationary distribution. | Lower the arrival rate, add servers or shorten service |

The last two rows are errors from `Solve`; they matter to library callers. `Resolve` rejects an open load at or above a station's server count before any backend runs.

## References

- J. R. Jackson, "Jobshop-like queueing systems," *Management Science* 10(1), 1963.
- F. Baskett, K. M. Chandy, R. R. Muntz and F. G. Palacios, "Open, closed, and mixed networks of queues with different classes of customers," *Journal of the ACM* 22(2), 1975.
