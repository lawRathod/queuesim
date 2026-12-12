---
title: mva
weight: 3
---

`mva` solves closed product-form networks exactly by mean value analysis. It gives the throughput, queue length and response time of every class at every station, and needs milliseconds for typical populations.

## What it accepts

- Every class is closed: it has a `population` and a `ref_station`, and never reaches `sink`.
- **FCFS stations** whose classes all have exponential service with the same mean. With one class, an FCFS station can have several servers.
- **PS stations** with one server and any service distribution.
- **Delay stations** (`servers: 0`) with any service distribution. Their demand acts as think time.
- With two or more classes, every queueing station has one server.
- The population lattice, the product of (population + 1) over classes, has at most 10 million points.

## Example

The central-server model: 20 users think for 5 s at terminals, then send a job to a CPU, which alternates with two disks until the job returns.

{{< spec "examples/central-server" >}}

```sh
queuesim analyze examples/specs/central-server.json -backends bounds,mva -set users=40
```

```text
cpu      all    utilization    -               0.955933
cpu      user   queue_len      -               8.85008
network  user   response_time  [3, 21.2]       3.36879
network  user   throughput     [1.52672, 5]    4.77967
```

At 40 users the CPU is 96% busy, throughput is 4.78 jobs per second against the bound of 5, and the response time per cycle is 3.37 s.

## Method

For one class with population \(N\), MVA steps the population from 1 to \(N\). At population \(n\), an arriving job sees the queue the network holds with \(n-1\) jobs (the arrival theorem), so a single-server station's residence time per cycle is

\[ R_k(n) = D_k \bigl(1 + Q_k(n-1)\bigr), \]

where \(D_k\) is the service demand, visits times mean service time. Throughput follows from the response time law, and Little's law gives the new queue lengths:

\[ X(n) = \frac{n}{Z + \sum_k R_k(n)}, \qquad Q_k(n) = X(n)\, R_k(n), \]

where \(Z\) is the total demand at delay stations. A station with \(c > 1\) servers is load dependent. MVA keeps its marginal queue-length distribution \(p_k(j)\) and uses service rate \(\min(j, c)\) at \(j\) jobs. With several classes, the recursion runs over the population lattice, and a class-\(r\) arrival sees the queue with one class-\(r\) job removed.

## Measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | each queueing station | busy fraction per server, all classes together |
| `throughput` | each station and class | visits per time unit |
| `queue_len` | each station and class | mean jobs present, waiting and in service |
| `response_time` | each station and class | mean time per visit |
| `response_time` | network, per class | time per cycle at queueing stations, excluding delay stations: \(N/X - Z\) |
| `throughput` | network, per class | cycles per time unit, counted at `ref_station` |

## Refusals

| Refusal | Why | Try instead |
|---|---|---|
| `mva needs every class closed` | MVA's recursion is over a fixed population. | `jackson` for open networks |
| `mva does not handle a finite capacity` | Blocking breaks product form. | `ctmc` |
| `FCFS needs exponential service with the same mean for every class (BCMP)` | Otherwise FCFS isn't product form. | `ctmc` for small models, `simulate` |
| `PS needs one server` | Multi-server PS isn't implemented. | `bounds`; no backend solves multi-server PS exactly |
| `mva does not support the priority discipline` (or `lcfs-pr`) | Priority isn't product form; LCFS-PR isn't implemented. | `ctmc` for priority |
| `mva does not handle more than one server per station with two or more closed classes` | Multiclass load-dependent MVA isn't implemented. | `ctmc` for small models, `simulate` |
| `the population lattice has more than 10 million points` | Exact multiclass MVA's cost grows with the product of populations. | `bounds`, `simulate` |

## References

- M. Reiser and S. S. Lavenberg, "Mean-value analysis of closed multichain queuing networks," *Journal of the ACM* 27(2), 1980.
- E. D. Lazowska, J. Zahorjan, G. S. Graham and K. C. Sevcik, *Quantitative System Performance*, Prentice Hall, 1984, chapters 6 and 7 ([free online](https://homes.cs.washington.edu/~lazowska/qsp/)).
- F. Baskett, K. M. Chandy, R. R. Muntz and F. G. Palacios, "Open, closed, and mixed networks of queues with different classes of customers," *Journal of the ACM* 22(2), 1975.
