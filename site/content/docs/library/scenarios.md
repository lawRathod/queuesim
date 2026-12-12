---
title: Scenarios and dashboard
weight: 6
---

A custom binary gives your model the same CLI and dashboard as the built-in scenarios. Register a [`lab.Scenario`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#Scenario), call [`cli.Main`](https://pkg.go.dev/github.com/lawRathod/queuesim/cli#Main), and `list`, `run`, `export`, and `serve` all work with your knobs, charts, digest, replay, and seed sweep.

## Register a scenario

`lab.Register` adds one scenario to the process-wide catalog. It panics on an empty ID, a nil `Run`, or a duplicate ID:

```text
lab: Register requires a scenario ID
lab: Register requires a Run function for scenario <id>
lab: duplicate scenario ID <id>
```

The last two messages append the scenario ID.

Registration normally happens before `cli.Main`:

```go
func main() {
	lab.Register(scenario())
	cli.Main()
}
```

A `Scenario` is catalog text, a knob surface, and a run function:

| Field | Purpose |
|---|---|
| `ID`, `Group`, `Model` | Stable identifiers for the picker and the run |
| `Title`, `Subtitle`, `Blurb` | What the scenario is and why it matters |
| `WhatToWatch` | Short observations shown with the run |
| `Knobs` | The adjustable surface |
| `Preset` | Per-scenario overrides of the knob defaults |
| `DefaultSeed` | Seed used when a request omits one |
| `Charts`, `Series` | The timeline layout and its keys |
| `Run` | Builds and runs the model for one knob set and seed |

The run function receives the fully resolved knob map: defaults first, then the preset, then user overrides. `lab.Execute` stamps the scenario ID and resolved knobs onto the returned `lab.Run`, fills in the model, charts, and series when the run leaves them empty, and resolves the seed.

## Knobs and charts

A [`Knob`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#Knob) has a stable `Key`, a `Label`, a `Group`, help text, a unit, and a control kind: `slider`, `number`, `toggle`, or `select`. Set `Min`, `Max`, `Step`, and `Default`; a select also carries `Options`.

Every user override is checked before a simulation is built:

```text
unknown knob %q
knob %q must be finite
knob %q = %g out of range [%g, %g]
```

A [`SeriesMeta`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#SeriesMeta) names one timeline key, its label, unit, and kind (`gauge`, `counter`, or `rate`). A [`Chart`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#Chart) groups series keys under a title and unit. If a run leaves `Series` or `Charts` empty, `Execute` fills them from the scenario's declarations.

[`lab.NewTrace`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#NewTrace) samples at most about 1,200 points over the horizon. Call `Trace.Maybe` from a tick hook with a pure read of the model. `Trace.Finish` derives per-second rate series from cumulative counters over a trailing window.

The run contract is small:

- `Seed` and `SimEndMs` identify the run and its horizon.
- `T` and `V` have the same number of frames.
- Every key in `Series` has one value per frame.
- `Metrics` holds the summary panel.
- `Digest` is deterministic for the same knob values and seed.

`Trace.Finish` fills every declared series, including a rate series that a short run never sampled. The digest is the replay contract: the dashboard runs the same request again and compares the string. The example's own test runs with `go test ./examples/custom-scenario`.

## The M/M/c example

[`examples/custom-scenario`](https://github.com/lawRathod/queuesim/tree/main/examples/custom-scenario) is a complete binary. Its `scenario()` declares the catalog metadata, `run()` builds an M/M/c queue with failures and fixed-delay retries, and `main()` registers and delegates.

The model uses the ordinary primitives:

- `model.NewPoissonSource` feeds arrivals into a waiting `TaskQueue`.
- A `model.Processor` with `Budget = servers` and exponential service is the M/M/c stage.
- A tick hook drains completed attempts. A failed attempt re-enters the waiting queue after `retry_ms`; after `max_retries` it becomes terminal.
- `lab.NewTrace` samples queue depth, in-flight servers, and cumulative counters. `Trace.Finish` derives the rate series.

Run the catalog and one scenario from the repository root:

```sh
go run ./examples/custom-scenario list
go run ./examples/custom-scenario run -scenario mmc-retry
```

The catalog places the new scenario beside the built-ins:

```text
Examples
  mmc-retry        M/M/c with retries
                   Four servers, 20% attempt failures, three retries
```

A run prints the summary. The run also returns a digest, which the dashboard uses for replay verification:

```text
mmc-retry  (mmc, seed 42)

  Jobs started                          826 jobs
  Completed                             821 jobs
  Failed                                  0 jobs
  Retries                               210 attempts
  Attempts per start                   1.25 ×
  Goodput                             41.08 /s
  Peak waiting                           16 jobs
```

The digest from this run is `mmc/v1 started=826 attempts=1031 completed=821 failed=0 retries=210 peak=16`. It is deterministic for the same knob values and seed.

Export the full trace, or serve the dashboard:

```sh
go run ./examples/custom-scenario export -scenario mmc-retry -o mmc.json
go run ./examples/custom-scenario serve
```

`serve` prints a local URL for the dashboard. Pick **M/M/c with retries** under **Examples**. The left panel holds the knobs, the charts show the timeline, and the outcome panel holds the summary and digest. The dashboard runs the same registered scenario through the same `lab.Execute` path as the CLI; the built-in Temporal and Tasqueue scenarios are registered too.

For a standalone runner without the CLI, import `lab` and call `lab.Execute(lab.Request{Scenario: "mmc-retry"})` directly. To make the model yours, replace `scenario()` and `run()` and keep the [`lab.Run`](https://pkg.go.dev/github.com/lawRathod/queuesim/lab#Run) contract. Build the model with the seeded `core.Simulation` and declare every random draw through a named substream. The [case studies](../case-studies/) show the same registration pattern used by the two built-in models.
