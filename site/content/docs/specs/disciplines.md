---
title: Disciplines
weight: 3
---

A discipline decides which waiting task gets the next free server. `fcfs` is the default and the only discipline the simulator serves; `ps` is exact at one server, `priority` is exact only in the CTMC, and `lcfs-pr` has no exact backend at all.

## The four disciplines

| Value | Rule |
|---|---|
| `fcfs` | First come, first served. The task that has waited longest runs next. This is the default when `discipline` is absent. |
| `ps` | Processor sharing. Each task at the station gets an equal share of one server. Exact backends implement the one-server case only. |
| `lcfs-pr` | Last come, first served, preemptive resume. A new arrival runs immediately and the preempted task resumes where it stopped. |
| `priority` | Preemptive priority. The waiting task with the lowest `priority` number runs next, and a higher-priority arrival preempts a lower-priority one. Every served class needs an entry in the station's `priority` map. |

At a `priority` station, a lower number means more priority. The values are integers with no fixed range; only their order matters.

## Which backends accept each

This table is for stations with `servers` above 0. Delay stations are below.

| Discipline | `bounds` | `jackson` | `mva` | `ctmc` | `simulate` |
|---|---|---|---|---|---|
| `fcfs` | yes | yes | yes | yes | yes |
| `ps` | yes, means only | one server | one server | one server | no |
| `lcfs-pr` | yes, means only | no | no | no | no |
| `priority` | no | no | no | one server, exponential service | no |

`bounds` answers from mean service demands, so it accepts `ps` and `lcfs-pr` but does not use the discipline beyond checking that it is not `priority`. Its answer for a `ps` or `lcfs-pr` station is the same as for `fcfs` with the same mean. `jackson` and `mva` implement one-server PS; a multi-server PS station is refused. `ctmc` implements one-server PS and one-server priority, and needs exponential service at a priority station. `simulate` serves FCFS only.

## Refusals you will see

These are the exact messages. Each refusal names the station and says which feature stopped the backend.

| Backend | Message | When |
|---|---|---|
| `bounds` | `bounds do not cover the priority discipline` | the station has `discipline: "priority"`. |
| `jackson` | `jackson does not support the priority discipline (want fcfs, ps or a delay station)` | the station has `discipline: "priority"`. |
| `mva` | `mva does not support the priority discipline (want fcfs, ps or a delay station)` | the station has `discipline: "priority"`. |
| `ctmc` | `priority needs one server` | a priority station has `servers` above 1. |
| `ctmc` | `priority needs exponential service (class "a" has erlang)` | a class served at a priority station does not have `exp` service. |
| `jackson` | `jackson does not support the lcfs-pr discipline (want fcfs, ps or a delay station)` | the station has `discipline: "lcfs-pr"`. |
| `mva` | `mva does not support the lcfs-pr discipline (want fcfs, ps or a delay station)` | the station has `discipline: "lcfs-pr"`. |
| `ctmc` | `lcfs-pr is not supported (want fcfs, ps, priority or a delay station)` | the station has `discipline: "lcfs-pr"`. |
| `simulate` | `the simulator serves FCFS only, not lcfs-pr` | the station has any discipline other than `fcfs`. The last word is the station's discipline. |
| `jackson`, `mva` | `PS needs one server (or servers 0 for a delay station)` | a PS station has more than one server. |
| `ctmc` | `ps needs one server (or servers 0 for a delay station)` | a PS station has more than one server. |
| `simulate` | `the simulator serves FCFS only, not ps` | the station has `discipline: "ps"`. |

## Delay stations

`servers: 0` declares infinitely many servers: a task starts service on arrival and never waits. The service mean is a delay, so a closed class uses it as think time. Every backend has a representation for a delay station; the class, arrival and distribution conditions in the table above still apply.

At `servers: 0`, `jackson`, `mva` and `ctmc` ignore `discipline` because there is no queue to schedule. `bounds` still refuses `priority` there, and `simulate` still refuses any discipline other than `fcfs`. The simulator also caps the tasks in flight at a delay station at the sum of the visiting closed populations, plus one million when an open class visits; above that it queues the excess.

## Capacity

`capacity` is the most tasks the station may hold, waiting plus in service. A task that arrives when the station is full is blocked and lost. The value must be a whole number of at least 1, and at least `servers` when `servers` is above 0. A finite capacity turns an open queue into a loss system.

| Backend | Finite capacity | What happens |
|---|---|---|
| `bounds` | no | `bounds do not cover a finite capacity` |
| `jackson` | no | `jackson does not handle a finite capacity` |
| `mva` | no | `mva does not handle a finite capacity` |
| `ctmc` | yes, for open classes | Refuses a capacity at a station visited by a closed class: `capacity on a station visited by closed class "user" is not supported`. |
| `simulate` | yes, for open classes | Refuses a station shared by open and closed classes, or whose capacity is below the total visiting closed population: `a finite capacity can drop tasks from closed class "machine"; the simulator cannot block and retry a closed population`. |

`ctmc` and `simulate` add a `blocking` measure: the fraction of arrival attempts that found the station full. The CTMC still needs `-truncation` for an open station without a capacity, so a fully capped network needs no flag but a partly capped one does.

The M/M/1/K example has one server, capacity 5, mean service 100 ms and an arrival rate of 0.008 per ms. The offered load is 0.8, and the station is full on 8.9% of arrivals.

{{< spec "examples/mm1k" >}}

```sh
queuesim analyze examples/specs/mm1k.json
```

```text
q        all    blocking       0.0888195     0.0899295 ±0.00282754

cross-checks: 7 comparisons, 0 flagged

not run:
  bounds: station q: bounds do not cover a finite capacity
  jackson: station q: jackson does not handle a finite capacity
  mva: class job: mva needs every class closed
  mva: station q: mva does not handle a finite capacity
```

The rows above the blocking line are omitted. `ctmc` and `simulate` both solve the loss system and agree on the blocking probability.

The [reference](../reference/) gives the field constraints, and [Errors](../errors/) covers the errors Resolve returns for an impossible capacity.
