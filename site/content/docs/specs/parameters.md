---
title: Parameters
weight: 5
---

A parameter is a named number that any `Num` field can reference as `"$name"`. `-set` replaces it at resolve time, so one file covers a sweep without editing JSON.

## References

The M/M/1 example declares `rate` and uses it in the arrival distribution:

{{< spec "validation/mm1-rho05" >}}

`"rate": "$rate"` in the arrival means "use the value of the `rate` parameter here". The value is 0.005 per ms, so the mean interarrival time is 200 ms and the load is \(0.005 \times 100 = 0.5\).

A reference can appear in any `Num` field: `population`, `servers`, `capacity`, a distribution's `mean`, `rate`, `scv`, `min` or `max`, and any routing probability. A reference is the whole string. `"rate": "1/$rate"` is not a reference and fails in Parse; use a literal or a parameter.

The name after `$` is looked up verbatim in `parameters`. It is case-sensitive. A missing name is a Resolve error, and the location of the reference appears in the message, such as `class "job".arrival.rate: unknown parameter $rat`. Parameters are plain numbers; a parameter cannot reference another parameter.

## -set

`-set` takes a comma-separated list of `name=value` pairs:

```sh
queuesim analyze validation/testdata/mm1-rho05.json \
  -set rate=0.008 -backends bounds,jackson
```

```text
q        all    utilization    0.8             0.8
q        job    response_time  -               500
network  job    response_time  [100, ∞]        500
network  job    throughput     [0.008, 0.01]   0.008
```

The load rises from 0.5 to 0.8, and the mean response time at `q` rises from 200 ms to 500 ms. Only the named parameter changes. The file is not written.

- The name must already exist in `parameters`. `-set nope=1` fails with `override $nope: the spec has no such parameter`.
- The value is parsed as a floating-point number. `-set rate=NaN` fails with `override $rate: NaN is not a finite number`.
- Values are in the same unit as the parameter's use. `rate` is per ms here, so 0.008 means 8 arrivals per second.
- Repeating a name in one `-set` is allowed; the last value wins.

`-json` reports the effective parameter map after overrides:

```sh
queuesim analyze validation/testdata/mm1-rho05.json \
  -set rate=0.008 -backends bounds,jackson -json | jq '.parameters'
```

```json
{
  "rate": 0.008
}
```

## Sweep a parameter

A shell loop over `-set` and `-json` covers a range. This one prints the load and the mean response time at `q` for four arrival rates:

```sh
for rate in 0.002 0.004 0.006 0.008; do
  queuesim analyze validation/testdata/mm1-rho05.json \
    -set rate=$rate -backends bounds,jackson -json |
    jq -r --arg rate "$rate" '
      [.results[] | select(.backend == "jackson") | .measures[]
       | select((.station == "q" and .name == "utilization")
             or ((.station // "") == "" and .name == "response_time"))]
      | "\($rate)\t\(.[0].value)\t\(((.[1].value * 1000 | round) / 1000))"'
done
```

```text
0.002	0.2	125
0.004	0.4	166.667
0.006	0.6	250
0.008	0.8	500
```

Each line is the arrival rate per ms, the utilization at `q`, and the network mean response time in ms. The `jackson` filter picks one backend so each loop iteration prints one row; `(.station // "")` matches network measures, which omit `station`.

The response time at load 0.8 is 500 ms, five times the 100 ms service mean. Near load 1 it grows without bound, which is why Resolve refuses an open station whose offered load reaches its server count.

## Sweeping routing

`-set` changes parameters, not literals. A routing row that mixes a parameter and a literal cannot be repaired by `-set`: overriding the parameter changes one cell and the literal stays, so the row no longer sums to 1. [Routing](../routing/) shows the failure and the fix. A parameter that changes an arrival rate, a service mean or a population is safe because no sum constraint ties it to another value.
