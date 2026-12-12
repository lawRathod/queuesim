---
title: Backends
weight: 4
---

A backend reads a resolved spec and returns either an answer or a list of refusals. Each refusal names the station or class it can't handle and says why. `queuesim analyze` runs every backend that doesn't refuse.

## Which backend answers my model

| Spec feature | `bounds` | `jackson` | `mva` | `ctmc` | `simulate` |
|---|---|---|---|---|---|
| Open classes | yes | yes | no | with a capacity or `-truncation` | yes |
| Closed classes | one class | no | yes | yes | yes |
| Several classes | open only | yes | yes | yes, if the state space is small | yes, if classes sharing a station route alike or each has one next stop |
| Several servers | yes | FCFS and delay | FCFS with one class | FCFS and delay | yes |
| Delay stations (`servers: 0`) | yes | yes | yes | yes | yes |
| Exponential service | yes | yes | yes | yes | yes |
| Erlang, hyperexponential service | means only | PS and delay only | PS and delay only | yes | yes |
| Deterministic, uniform, lognormal service | means only | PS and delay only | PS and delay only | no (also not at delay stations) | yes |
| FCFS with different means per class | means only | no | no | yes, small models | yes |
| Non-Poisson arrivals | means only | no | not applicable | no | yes |
| PS | yes | one server | one server | one server | no |
| Priority (preemptive) | no | no | no | one server, exponential | no |
| LCFS-PR | yes | no | no | no | no |
| Finite capacity | no | no | no | stations only open classes visit | stations only open classes visit, or only closed classes whose total population fits the capacity |

"Means only" means the backend accepts the spec but its answer depends only on mean service times, as operational bounds do.

## Kinds of answer

- **Exact** (`jackson`, `mva`, `ctmc`): the value the model implies, up to floating-point error and, for a truncated CTMC, the probability mass it reports cutting off.
- **Bound** (`bounds`): an interval the true value must lie in, whatever the service distributions are.
- **Estimate** (`simulate`): the mean of independent replications, with a confidence interval.

## Cost

| Backend | Typical time | Grows with |
|---|---|---|
| `bounds`, `jackson` | under 1 ms | stations and classes |
| `mva` | milliseconds | the product of class populations; refuses above 10 million |
| `ctmc` | milliseconds to seconds | the state space; refuses above `-max-states` (1,000,000) |
| `simulate` | seconds | horizon × replications |
