---
title: Reference
weight: 1
---

Every key of a spec file appears below, with the type it must have and the checks Resolve makes. Parsing is strict: an unknown key or a value of the wrong type fails before Resolve runs. A `Num` is either a JSON number or a `"$name"` parameter reference; most numeric fields use it.

## Num

A `Num` is a JSON number, such as `100` or `0.008`, or a string of the form `"$name"`, such as `"$rate"`. The part after `$` is looked up verbatim in `parameters`. A string must start with `$` and have at least one character after it. The reference must name a declared parameter, and the resulting value must be finite. There are no expressions and no arithmetic inside a spec.

`parameters` values are plain numbers. A parameter cannot be defined in terms of another parameter.

## Spec

The top level of a spec file.

| JSON name | Type | Required | Default | Unit | Constraints |
|---|---|---|---|---|---|
| `name` | string | yes | none | none | Non-empty. Used as the report title. |
| `time_unit` | string | yes | none | sets every time and rate | Exactly `"ms"` or `"s"`. |
| `parameters` | object of number | no | empty | whatever the field that uses it needs | Every value must be finite. Keys may be any non-empty string; `"$name"` references use them verbatim. |
| `classes` | array of `Class` | yes | none | none | At least one class. |
| `stations` | array of `Station` | yes | none | none | At least one station. |
| `routing` | object keyed by class name | yes | none | probability | One entry per class. Every key must name a declared class. |

`time_unit` does not convert anything. It names the unit of every mean, minimum and maximum time in the file, and the reciprocal unit of every rate. A mean of `100` in a spec with `"time_unit": "ms"` is 100 ms.

## Class

One customer class. A class is either open or closed.

| JSON name | Type | Required | Default | Unit | Constraints |
|---|---|---|---|---|---|
| `name` | string | yes | none | none | Non-empty and unique among classes. |
| `arrival` | `Dist` | exactly one of `arrival` and `population` | none | time | Makes the class open. The distribution describes interarrival times. |
| `population` | `Num` | exactly one of `arrival` and `population` | none | tasks | Makes the class closed. A whole number of at least 1. |
| `ref_station` | string | closed classes | none | none | Must name a declared station. The station must have a routing row, and the class's cycle starts and ends there. Forbidden on an open class. |

Setting both `arrival` and `population`, or neither, is an error. A closed class's population is constant: tasks never enter from `source` or leave through `sink`.

## Station

One service center.

| JSON name | Type | Required | Default | Unit | Constraints |
|---|---|---|---|---|---|
| `name` | string | yes | none | none | Non-empty and unique among stations. `source` and `sink` are reserved. |
| `servers` | `Num` | no, but write it | 0 | servers | A whole number of at least 0. `0` means infinitely many servers, a delay station. |
| `discipline` | string | no | `"fcfs"` | none | One of `fcfs`, `ps`, `lcfs-pr` or `priority`. Any other value is an error. |
| `capacity` | `Num` | no | unbounded | tasks | A whole number of at least 1. When `servers` is above 0, it must be at least `servers`. Bounds tasks waiting plus in service. |
| `service` | object keyed by class name | for every class that visits | none | time | Keys must name declared classes. Every class with a positive visit ratio needs a distribution here. |
| `priority` | object keyed by class name | with the `priority` discipline, for every served class | none | none | Only valid with `discipline: "priority"`. Every key must name a class served here. A lower value is served first. |

An omitted `servers` key decodes as 0, which declares a delay station. Write `servers` explicitly unless that is what you mean.

A finite `capacity` includes the task in service. `capacity: 1` at a one-server station has no waiting room: a task that arrives while the server is busy is blocked and lost. At `capacity: 5` and one server, four tasks can wait.

## Dist

A service-time or interarrival-time distribution. Resolve reduces every kind to a mean and a squared coefficient of variation (SCV), so a backend that needs only moments never reads the kind.

| JSON name | Type | Required | Default | Unit | Constraints |
|---|---|---|---|---|---|
| `dist` | string | yes | none | none | One of `exp`, `det`, `erlang`, `hyperexp`, `uniform` or `lognormal`. Any other value is an error. |
| `mean` | `Num` | one of `mean` and `rate`, except for `uniform` | none | time | Greater than 0. Forbidden for `uniform`. |
| `rate` | `Num` | one of `mean` and `rate`, except for `uniform` | none | 1/time | Greater than 0. Resolve sets the mean to \(1/\text{rate}\). Forbidden for `uniform`. |
| `k` | integer | `erlang` | 0 | phases | At least 1 for `erlang`. Must be absent or 0 for every other kind. |
| `scv` | `Num` | `hyperexp` and `lognormal` | none | dimensionless | Greater than 0. For `hyperexp` it must be greater than 1. Forbidden for every other kind. |
| `min` | `Num` | `uniform` | none | time | At least 0, and less than `max`. Forbidden for every other kind. |
| `max` | `Num` | `uniform` | none | time | Greater than `min`. Forbidden for every other kind. |

Setting both `mean` and `rate` is an error. A non-uniform distribution with neither is also an error. `uniform` takes neither; it needs both `min` and `max`.

`k` is a JSON integer. A fractional `k` fails in Parse, before Resolve. A negative `k` reaches Resolve and fails the `k >= 1` check for `erlang`.

## Routing

`routing` is an object keyed by class name. Each class's value is a `Routing`: an object keyed by a from-node, whose value is an object mapping to-nodes to probabilities.

| JSON name | Type | Required | Default | Unit | Constraints |
|---|---|---|---|---|---|
| `routing` | object keyed by class name | yes | none | probability | One entry per class. Keys must name declared classes. |
| from-node | `"source"`, or a station name | open classes need `"source"`; closed classes need `ref_station` | none | none | `"sink"` has no outgoing row. A closed class cannot use `"source"`. |
| to-node | a station name, or `"sink"` | every row must sum to 1 | none | probability | Each value is a `Num` in \([0,1]\). A row's values must sum to 1 within \(10^{-9}\) after substitution. |
| `"source"` | to-node | open classes | none | none | `source` cannot route straight to `"sink"`. Nothing may route to `source`. |
| `"sink"` | to-node | open classes | none | none | A closed class can never reach `sink`. |

A station that receives traffic must have a row, and a class that has a row for a station must have a service distribution there. Resolve also refuses a class whose tasks can reach a station but never reach `sink` (open) or `ref_station` (closed). [Routing](routing/) gives the traffic equations and an example of a row that breaks after an override.

## Values Resolve derives

You do not write these fields, but they explain the constraints above:

- **Visit ratio** \(v_{cs}\): mean visits to station \(s\) per arrival of class \(c\) (open) or per visit to `ref_station` (closed). Resolve solves the traffic equations for it.
- **Demand** \(D_{cs}=v_{cs}\bar S_{cs}\): mean service demand at station \(s\), where \(\bar S_{cs}\) is the mean service time. Every backend reads this.
- **Open load** at station \(s\): \(\sum_c \lambda_c D_{cs}\), where \(\lambda_c\) is an open class's arrival rate. A station with \(c>0\) servers and no finite capacity must stay below \(c\), or its queue grows without bound and Resolve refuses the spec.

The [errors](errors/) page lists every message Resolve can return.
