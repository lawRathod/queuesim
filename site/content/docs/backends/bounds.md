---
title: bounds
weight: 1
---

`bounds` returns an interval the true answer must lie in, whatever the service distributions are. For an open network it gives each station's exact utilization, a throughput limit from the bottleneck and a response-time floor; for one closed class it gives asymptotic intervals for throughput and response time.

## What it accepts

- Any number of open classes, or exactly one closed class. It refuses a mix and it refuses a second closed class.
- Any service distribution. It reads only the mean, so exponential, deterministic, Erlang, hyperexponential, uniform and lognormal service all produce the same interval.
- FCFS, PS and LCFS-PR, with any server count. A delay station (`servers: 0`) is allowed.
- No finite capacity and no priority discipline.

## Example

The open web tier from [Your first model](../../start/first-model/): one request class, a load balancer, four application servers and a database.

{{< spec "examples/web-tier" >}}

```sh
queuesim analyze examples/specs/web-tier.json -backends bounds
```

```text
web-tier  (times in ms)

station  class  measure        bounds (bound)
lb       all    utilization    0.08
app      all    utilization    0.2
db       all    utilization    0.373333
network  req    response_time  [156.667, ∞]
network  req    throughput     [0.008, 0.0214286]

cross-checks: 0 comparisons, 0 flagged
```

A request makes 3.333 visits to `app` and 2.333 visits to `db`, so its total demand is \(10 + 3.333 \times 30 + 2.333 \times 20 = 156.667\) ms. That is the response-time floor. The database is the bottleneck: its demand is \(2.333 \times 20 = 46.667\) ms and its utilization is \(0.008 \times 46.667 = 0.373333\). The throughput upper endpoint is \(0.008 / 0.373333 = 0.0214286\) per ms, or one request per 46.667 ms.

For a closed network, take the central server at 40 users:

```sh
queuesim analyze examples/specs/central-server.json -backends bounds -set users=40
```

```text
central-server  (times in s)

station  class  measure        bounds (bound)
network  user   response_time  [3, 21.2]
network  user   throughput     [1.52672, 5]

cross-checks: 0 comparisons, 0 flagged
```

Each cycle uses \(D = 0.53\) s at the CPU and disks and \(Z = 5\) s of think time at the terminals. The largest per-server demand is \(D_{\max} = 0.2\) s at the CPU. With \(N = 40\) jobs the endpoints are exactly the values in the table: throughput between \(40/(40 \times 0.53 + 5) = 1.52672\) and \(\min(40/(0.53 + 5), 1/0.2) = 5\) cycles per second, and response time between \(\max(0.53, 40 \times 0.2 - 5) = 3\) and \(40 \times 0.53 = 21.2\) s.

## Method

For an open network the per-station utilization is exact:

\[ U_s = \frac{1}{c_s} \sum_c \lambda_c D_{cs}, \qquad D_{cs} = v_{cs} m_{cs}, \]

where \(v_{cs}\) is the mean number of visits class \(c\) makes to station \(s\) per arrival and \(m_{cs}\) is its mean service time there. The backend reports \(U_s\) as a zero-width interval and skips delay stations, which have no utilization.

Each open class must spend at least its total demand, so

\[ R_c \ge \sum_s D_{cs}. \]

The throughput endpoint comes from the busiest station. If every class's arrival rate grows by the same factor \(k\), every utilization grows by \(k\), and the first station saturates at \(k = 1/U_{\max}\). The class throughput at that point is

\[ X_c \le \frac{\lambda_c}{U_{\max}}. \]

When \(U_{\max} = 0\) the code leaves the upper endpoint at infinity. For a single class the endpoint is simply \(1/\max_s D_s/c_s\).

For one closed class with population \(N\), split the demands into \(D\) at queueing stations and \(Z\) at delay stations, and let \(D_{\max} = \max_s D_s/c_s\) over queueing stations. The asymptotic bounds are

\[ X_{\min} = \frac{N}{N D + Z}, \qquad X_{\max} = \min\left(\frac{N}{D + Z}, \frac{1}{D_{\max}}\right), \]

and

\[ R_{\min} = \max\left(D, N D_{\max} - Z\right), \qquad R_{\max} = N D. \]

The lower throughput endpoint follows from the response-time law with \(R \le N D\). The upper endpoint is the smaller of the response-time-law value at \(R \ge D\) and the bottleneck limit \(X \le 1/D_{\max}\). The response floor is the larger of the total demand and the time the bottleneck needs to clear \(N\) jobs after think time. The ceiling is \(N\) times the total demand, the time when all \(N\) jobs queue at every station in turn.

Every endpoint uses mean demands only. The bounds hold for any service-time distribution and for the work-conserving disciplines this backend accepts. They are the operational and asymptotic bounds of Denning and Buzen (1978) and Lazowska et al. (1984, chapter 5).

For exact values on a product-form network, use [jackson](../jackson/) or [mva](../mva/); for a capacity or priority, use [ctmc](../ctmc/) or [simulate](../simulate/).

## Measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | each station with servers, open networks | exact busy fraction per server, all classes together |
| `response_time` | network, per open class | lower endpoint \(\sum_s D_{cs}\); upper endpoint infinity |
| `throughput` | network, per open class | \([\lambda_c, \lambda_c/U_{\max}]\), the throughput if every arrival rate grows together |
| `response_time` | network, one closed class | \([\max(D, N D_{\max} - Z), N D]\) |
| `throughput` | network, one closed class | \([N/(N D + Z), \min(N/(D + Z), 1/D_{\max})]\) |

A bound stores its lower endpoint in `Value` and `Lo`, and its upper endpoint in `Hi`. For a closed class the backend reports only the two network measures; it does not report per-station utilization, queue length or response time.

## Refusals

| Refusal | Why | Try instead |
|---|---|---|
| `bounds do not cover a finite capacity` | A finite capacity changes the queue-length distribution and the loss process, which these mean-value bounds do not model. | `ctmc` for a small model, `simulate` |
| `bounds do not cover the priority discipline` | The asymptotic bounds assume the disciplines the backend accepts; preemptive priority needs a different analysis. | `ctmc` for one server and exponential service |
| `bounds handle at most one closed class` | The closed asymptotic bounds are stated for one population. | `mva` for a product-form closed network, `ctmc` or `simulate` |
| `bounds cannot mix open and closed classes` | The open and closed formulas apply to separate networks. | Split the model, or use `ctmc` or `simulate` |

The backend's `Solve` only repeats these refusals; it has no other error path.

## References

- P. J. Denning and J. P. Buzen, "The operational analysis of queueing network models," *ACM Computing Surveys* 10(3), 1978.
- E. D. Lazowska, J. Zahorjan, G. S. Graham and K. C. Sevcik, *Quantitative System Performance*, Prentice Hall, 1984, chapter 5 ([free online](https://homes.cs.washington.edu/~lazowska/qsp/)).
