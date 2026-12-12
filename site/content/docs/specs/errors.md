---
title: Errors
weight: 6
---

Parse stops at the first malformed value in the JSON. Resolve collects every problem it finds and returns them together, so one run lists every bad field it reached. A backend refusal is not an error: the backend is skipped, and the report names it under `not run`.

A bad spec prints `queuesim: spec: invalid:` and then one two-space-indented line per problem, and the command exits 1:

```text
queuesim: spec: invalid:
  name is required
  time_unit must be "ms" or "s", got ""
  at least one class is required
  at least one station is required
```

The rows below quote the format strings from `spec/spec.go` and `spec/resolve.go`. `%q` prints a quoted name, `%v` prints a value, `%d` prints an integer, and `%s` prints a location that Resolve builds. Each section says what `%s` is there. The Parse rows quote the text that `encoding/json` supplies after the `spec:` prefix.

## Reading the file

Parse and Load run before Resolve. Their messages start with `spec:` and stop at the first problem. `encoding/json` supplies the text after `spec: json:`; it varies with the value, but the prefix and the cause are stable.

| Message | What it means | How to fix it |
|---|---|---|
| `spec: json: unknown field "extra"` | The object has a key that is not a field of its type. Parse disallows unknown fields so a typo cannot be ignored. | Remove the key, or correct its spelling. Check the [reference](../reference/) for the exact name. |
| `spec: json: cannot unmarshal string into Go struct field Spec.classes of type []spec.Class` | A value has the wrong JSON type, such as a string where an array belongs. The message names the Go field and type. | Use the type in the reference: string, number, array or object. |
| `spec: invalid character '}' looking for beginning of object key string` | The JSON is not syntactically valid, here because of a trailing comma. | Fix the punctuation. A JSON validator finds the position. |
| `spec: unexpected EOF` | The file ends before the object does. | Close every brace and bracket. |
| `spec: number reference "rate" must look like "$name"` | A `Num` is a string, but it does not start with `$` or has nothing after `$`. | Write `"$rate"` with no spaces, or write a JSON number. |
| `spec: want a number or a "$name" reference, got true` | A `Num` is a boolean, array or object. Only a number or a `"$name"` string is allowed. | Replace the value with a number or a parameter reference. |
| `spec: trailing data after the spec object` | The file contains a second JSON value after the spec object. | Keep one top-level object. |
| `spec: open no-such.json: no such file or directory` | Load could not open the file. The rest of the message is the operating system error. | Check the path and its permissions. |

A JSON `null` is not a Parse error. In a non-pointer `Num`, such as `servers` or a routing cell, it decodes as 0; in a pointer field such as `mean`, `capacity`, `population`, `min` or `max`, it means absent. Resolve then applies the field's constraint, so `servers: null` is a delay station and `mean: null` gives `mean or rate is required`.

## Parameters and overrides

`%s` is the location that used the number, such as `station "q".servers`, `class "job".arrival.rate`, or `class "job" routing from "q"`. A JSON file cannot express NaN or infinity; the finite checks catch values supplied by a Go caller or by `-set`.

| Message | What it means | How to fix it |
|---|---|---|
| `parameter $%s: %v is not a finite number` | A value in `parameters` is NaN or infinite. | Use a finite number. |
| `override $%s: the spec has no such parameter` | `-set` named a parameter that the file does not declare. | Use a declared name, or add it to `parameters`. |
| `override $%s: %v is not a finite number` | A `-set` value is NaN or infinite, for example `-set rate=NaN`. | Use a finite number. |
| `%s: unknown parameter $%s` | A `"$name"` reference names a parameter that does not exist. | Add the parameter, or correct the spelling. Names are case-sensitive. |
| `%s: %v is not a finite number` | A literal `Num` is NaN or infinite. | Use a finite literal. |

## Header

These messages come from the four required top-level fields.

| Message | What it means | How to fix it |
|---|---|---|
| `name is required` | `name` is absent or empty. | Give the spec a non-empty name. |
| `time_unit must be "ms" or "s", got %q` | `time_unit` is absent or not one of the two units. The empty string appears as `""`. | Set `"time_unit": "ms"` or `"time_unit": "s"`. |
| `at least one class is required` | `classes` is absent or empty. | Declare at least one class. |
| `at least one station is required` | `stations` is absent or empty. | Declare at least one station. |

## Stations

`%s` is a station location, such as `station "q"`, `station "q".servers` or `station "q".capacity`.

| Message | What it means | How to fix it |
|---|---|---|
| `station %d: name is required` | The station at this zero-based index has no name. | Give every station a non-empty name. |
| `station %q: %q is reserved for routing` | The station is named `source` or `sink`. | Rename it. Those two names are reserved for routing. |
| `station %q: duplicate name` | Two stations have the same name. | Give each station a unique name. |
| `%s: unknown discipline %q (want fcfs, ps, lcfs-pr or priority)` | `discipline` is not one of the four values. | Use `fcfs`, `ps`, `lcfs-pr` or `priority`, or omit it for `fcfs`. |
| `%s: %v must be a whole number of at least %d` | A count is fractional, negative or too large. The message names the count and the minimum. `servers` has minimum 0; `capacity` has minimum 1. | Use a whole number at or above the minimum. |
| `%s: capacity %d is below the %d servers` | `capacity` is smaller than `servers`. A station cannot hold fewer tasks than its servers. | Raise `capacity` to at least `servers`, or lower `servers`. |
| `%s.service: unknown class %q` | A key in `service` is not a declared class. | Use a declared class name, or remove the entry. |
| `%s: priority discipline needs a priority for class %q` | A class served at a `priority` station has no entry in `priority`. | Add a priority number for every served class. |
| `%s: priority is only valid with the priority discipline` | A station has a `priority` map but its discipline is not `priority`. | Remove the map, or set `discipline: "priority"`. |
| `%s.priority: class %q is not served here` | A key in `priority` is not a class served at this station, or is not a declared class. | Remove the entry, or add service for that class. |
| `station %q: class %q visits it but has no service entry` | The class's routing reaches the station, but `service` has no distribution for it. This catches a reachable station that the `source` row enters, which the per-row check cannot see. | Add a service distribution for the class, or remove the route. |

## Classes

`%s` is a class location, such as `class "job"` or `class "job".population`.

| Message | What it means | How to fix it |
|---|---|---|
| `class %d: name is required` | The class at this zero-based index has no name. | Give every class a non-empty name. |
| `class %q: duplicate name` | Two classes have the same name. | Give each class a unique name. |
| `%s: set arrival (open) or population (closed), not both` | The class has both `arrival` and `population`. | Remove one. `arrival` makes it open; `population` makes it closed. |
| `%s: set arrival (open) or population (closed)` | The class has neither `arrival` nor `population`. | Add one. |
| `%s: ref_station is only for closed classes` | An open class has `ref_station`. | Remove `ref_station`, or make the class closed with a `population`. |
| `%s: a closed class needs ref_station naming a station, got %q` | A closed class has no `ref_station`, or the name is not a declared station. | Add `ref_station` with a declared station name. |
| `%s: %v must be a whole number of at least %d` | `population` is fractional, below 1 or too large. `%s` is `class "job".population`. | Use a whole number of at least 1. |
| `%s: routing is required` | The class has no entry in the top-level `routing` object. | Add a routing table for the class. |

## Distributions

`%s` is the distribution's location: `station "q".service["job"]` for service, or `class "req".arrival` for an arrival.

| Message | What it means | How to fix it |
|---|---|---|
| `%s: uniform takes min and max, not mean or rate` | A `uniform` distribution has `mean` or `rate`. | Remove them and set `min` and `max`. |
| `%s: uniform needs min and max` | A `uniform` distribution is missing `min` or `max`. | Set both bounds. |
| `%s: uniform needs 0 <= min < max, got [%v, %v]` | The uniform bounds are negative, equal or reversed. | Use two numbers with \(0 \le \text{min} < \text{max}\). |
| `%s: only uniform takes min and max` | A non-uniform distribution has `min` or `max`. | Remove them. |
| `%s: set mean or rate, not both` | A non-uniform distribution has both. | Keep one. They are reciprocals. |
| `%s: mean or rate is required` | A non-uniform distribution has neither. | Set one. |
| `%s.mean: %v must be > 0` | The mean is zero or negative. | Use a positive mean. |
| `%s.rate: %v must be > 0` | The rate is zero or negative. | Use a positive rate. |
| `%s: only erlang takes k` | A kind other than `erlang` has a nonzero `k`. | Remove `k`, or change the kind to `erlang`. |
| `%s: only hyperexp and lognormal take scv` | A kind other than `hyperexp` or `lognormal` has `scv`. | Remove `scv`. |
| `%s: erlang needs k >= 1` | An `erlang` distribution has `k` below 1. | Set `k` to a whole number of at least 1. |
| `%s.scv is required` | A `hyperexp` or `lognormal` distribution has no `scv`. | Set a positive `scv`. |
| `%s.scv: %v must be > 0` | The SCV is zero or negative. | Use a positive SCV. |
| `%s: hyperexp needs scv > 1, got %v` | A `hyperexp` distribution has `scv` at or below 1. | Use an SCV above 1, or use `exp` for SCV 1. |
| `%s: unknown distribution %q (want exp, det, erlang, hyperexp, uniform or lognormal)` | `dist` is not one of the six kinds. | Use one of the six names. |

A `mean` or `rate` that is a `"$name"` reference can also fail with `%s.mean: unknown parameter $%s` or `%s.rate: %v is not a finite number`. Those use the parameter messages above.

## Routing

For a row, `%s` is `class "req" routing from "app"`; for a whole class, it is `class "req"`.

| Message | What it means | How to fix it |
|---|---|---|
| `routing: unknown class %q` | The top-level `routing` object has a key that is not a class. | Remove the key, or declare the class. |
| `%s: routing is required` | The class has no routing table. | Add one. |
| `%s: a closed class has no source` | A closed class has a `source` row. | Remove it. Closed tasks cycle from `ref_station`. |
| `%s: sink has no outgoing routing` | A routing object has a row keyed by `sink`. | Remove it. `sink` is an exit, not a place tasks leave. |
| `%s: unknown station` | A row is keyed by a name that is not `source`, `sink` or a declared station. | Correct the name. |
| `%s: station has no service entry for this class` | A row names a station where the class has no service distribution. | Add the service entry, or remove the row. |
| `%s to %q: probability %v must be in [0, 1]` | A cell is below 0 or above 1. | Use a probability in \([0,1]\). |
| `%s: a closed class never reaches the sink` | A closed class routes to `sink`. | Route back into the cycle, toward `ref_station`. |
| `%s: source cannot route straight to sink` | The `source` row sends an arrival directly to `sink`. | Send it to a station first. |
| `%s: nothing routes to source` | A row sends a task to `source`. | Send it to a station or to `sink`. |
| `%s to %q: unknown station` | A cell's destination is not a declared station or `sink`. | Correct the destination. |
| `%s: probabilities sum to %v, want 1` | The row's values do not sum to 1 within \(10^{-9}\). | Make the row sum to 1. This is the message a bad parameter override usually produces. |
| `%s: an open class needs a routing row from source` | An open class has no `source` row. | Add one that sums to 1. |
| `%s: tasks reach station %q but it has no routing row` | The station receives traffic from `source` or another station, but has no row. | Add its row. |
| `%s: ref_station %q has no routing row` | A closed class's `ref_station` has no row. | Add the row that starts the cycle. |

## Traffic equations and stability

These come after routing has passed. A class prefix names the class.

| Message | What it means | How to fix it |
|---|---|---|
| `class %q: tasks reaching station %q can never leave the network` | An open class can reach a station, but from there no path reaches `sink`. | Add a path to `sink`, or remove the route into the trap. |
| `class %q: tasks reaching station %q never return to ref_station` | A closed class can reach a station that has no path back to `ref_station`. | Add a path back to the reference station. |
| `class %q: traffic equations are singular` | The routing matrix does not determine a unique visit ratio. | Give every reachable station a row, and make sure the cycle through `ref_station` is connected. |
| `station %q: open load %.4g is at or above its %d servers, so its queue grows without bound` | The offered load from open classes is at least the station's server count, and the station has no finite capacity. | Raise `servers`, lower the arrival rate or service demand, or give the station a `capacity` so excess tasks are lost. |

## Order of checks

Resolve first collects parameter, override, header and name errors. If it finds any, it stops there. Otherwise it collects station, class, distribution and routing errors and stops again if there are any. It then solves the traffic equations, and finally checks open load. A message from a later group therefore means the earlier groups passed.
