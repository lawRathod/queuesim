# Custom scenario

This example is a complete `queuesim` binary with its own model. It registers
an M/M/c queue with failures and fixed-delay retries, then hands the same
`lab.Scenario` to the standard CLI: `list`, `run`, `export`, and `serve` all
work, including the dashboard, knobs, charts, digest, replay, and seed sweep.

```
examples/custom-scenario/main.go
  knobs, preset, series, charts   catalog metadata for the UI
  scenario()                      the lab.Scenario value
  run()                           builds a model.TopologyBuilder
  main()                          lab.Register(scenario()); cli.Main()
```

## Run it

From the repository root:

```bash
go run ./examples/custom-scenario list
go run ./examples/custom-scenario run -scenario mmc-retry
go run ./examples/custom-scenario export -scenario mmc-retry -o mmc.json
go run ./examples/custom-scenario serve
```

`serve` prints a URL; open it and pick **M/M/c with retries** under
**Examples**. The built-in scenarios are registered too, so the same binary
can run Temporal and Tasqueue experiments.

To run the test:

```bash
go test ./examples/custom-scenario
```

## The model

The model follows the ordinary `model` primitives:

- `model.NewPoissonSource` feeds arrivals into a waiting `TaskQueue`.
- A `model.Processor` with `Budget = servers` and exponential service times is
  the M/M/c service stage.
- A tick hook drains completed attempts. A failed attempt re-enters the waiting
  queue after `retry_ms`; after `max_retries` it becomes terminal.
- `lab.NewTrace` samples queue depth, in-flight servers, and cumulative
  counters. `Trace.Finish` derives the per-second rate series.
- `lab.Run` carries the timeline, summary metrics, charts, and a deterministic
  digest. `Execute` stamps the scenario ID, model, and knobs, and fills in the
  scenario's charts and series if the run leaves them empty.

## Make it yours

1. Replace `scenario()` metadata and `run()` with your model.
2. Keep the `lab.Run` contract: `T` and `V` have the same number of frames;
   every series in `Series` has a value per frame; `Digest` is deterministic
   for the same knob values and seed.
3. Build the model with the seeded `core.Simulation` and declare every random
   draw through a named substream.
4. Register the scenario before `cli.Main()`.

For a standalone runner without the CLI, import `lab` and call
`lab.Execute(lab.Request{Scenario: "mmc-retry"})` directly.
