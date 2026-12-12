# queuesim

**Declare a queueing network once. Solve it five ways.**

queuesim analyzes queueing networks. You write a model as a JSON spec, and
`queuesim analyze` solves it with operational bounds, Jackson networks, exact
MVA, a continuous-time Markov chain and a deterministic simulator. It prints
the answers side by side and flags any pair that disagrees. A backend that
can't solve a model names the station or class that stops it.

**Documentation: <https://lawrathod.github.io/queuesim/>**

## Quick start

Requires Go 1.25 or newer.

```bash
go install github.com/lawRathod/queuesim/cmd/queuesim@latest
git clone https://github.com/lawRathod/queuesim && cd queuesim
queuesim analyze examples/specs/web-tier.json -truncation 30
```

```text
station  class  measure        bounds (bound)      jackson (exact)  ctmc (exact)  simulate (estimate)
db       all    utilization    0.373333            0.373333         0.373333      0.37442 ±0.0027875
network  req    response_time  [156.667, ∞]        185.637          185.637       186.15 ±1.12807
network  req    throughput     [0.008, 0.0214286]  0.008            0.008         0.00800633 ±4.51103e-05

cross-checks: 57 comparisons, 0 flagged
```

[Your first model](https://lawrathod.github.io/queuesim/docs/start/first-model/)
walks through this spec and its output.

## Five backends, one spec

A spec lists classes, stations, service distributions and routing, with
`"$name"` parameters you can override from the command line:

```sh
queuesim analyze examples/specs/central-server.json -set users=40
queuesim analyze examples/specs/mm1k.json -backends ctmc,simulate -json
```

| Backend | Answer | Covers |
|---|---|---|
| `bounds` | intervals | open networks, or one closed class; any service distribution |
| `jackson` | exact | open product-form networks (FCFS exponential, PS, delay) |
| `mva` | exact | closed product-form networks: multiclass, or multi-server with one class |
| `ctmc` | exact | small models with Erlang or hyperexponential service, capacities at open-class stations, priority, and multiclass FCFS; open models need `-truncation` |
| `simulate` | 95% CI | FCFS networks with any distribution, via the simulator |

A backend that can't solve a spec says which station or class stops it. An
exact answer must match other exact answers, fall inside bounds, and fall
inside the simulation's confidence interval. About one exact-against-simulation
comparison in twenty misses by chance, so the report gives the number of
comparisons beside the flags, and the command exits 1 when any are flagged.
Raise `-confidence` (for example to 0.999) when comparing many measures.
Simulation's default horizon is capped at 1,000,000 ms; pass `-horizon` for
tighter intervals. [examples/specs](examples/specs) has specs to start from,
and the [backend guide](https://lawrathod.github.io/queuesim/docs/backends/)
says which backend accepts what.

## Beyond specs: the Go library and the dashboard

Retries, polling, fan-out, timeouts and replayed traces don't fit a spec.
For those, queuesim is a Go library for deterministic queue-network
simulation, with replications, confidence intervals and CSV export. See the
[Go library docs](https://lawrathod.github.io/queuesim/docs/library/) and the
programs in [examples/](examples/).

The library ships with two case studies, **Temporal's matching and history
machinery** and a **Tasqueue worker pool**, and an interactive dashboard that
plays them back:

```bash
queuesim serve -open      # the dashboard on http://localhost:8080
queuesim list             # the fifteen scenarios
queuesim run -scenario retry-storm -set retry_max_attempts=8
```

![queuesim dashboard](docs/screenshot.png)

### What the dashboard does

- **Pick a scenario.** Fifteen curated experiments show healthy behaviour,
  retry amplification, worker bottlenecks, outages, fan-out, chains, groups,
  poison jobs, and scheduled work.
- **Turn knobs.** Arrival rate, poller counts, dispatch throttles, retry
  budgets, fault windows, shard counts, queue capacities, worker concurrency.
  Every knob explains itself in the UI.
- **Watch the mechanism map.** Queue depths fill as tasks accumulate; parked
  pollers and in-flight executions update live while the timeline plays.
- **Read the observations.** Every run ends with rule-derived notes that name
  the mechanism the numbers point at ("the dispatch throttle is the
  bottleneck", "retry amplification", "the activity fleet is saturated") —
  a starting hypothesis, not a verdict.
- **Scrub and hover the timeline.** Hover any chart for the value at that
  instant; click to jump the playhead. The whole trace is downloadable JSON,
  not a screenshot.
- **Prove determinism.** *Verify replay* reruns the exact request and compares
  the digest. *Sweep seeds* runs the same config across eight seeds — enough
  to see which conclusions are robust and which are one random draw.
- **Compare runs.** Pin a run, change a knob, run again: KPI deltas and ghost
  lines show what changed. The **Copy CLI** button turns the same experiment
  into a command you can rerun in a terminal.

#### The timeline, up close

![timeline with observations and a hover tooltip](docs/screenshot-timeline.png)

The observations are rule-derived from the same trace you can download; the
tooltip and the click-to-scrub cursor make the trace an instrument rather than
a picture.

### Scenarios

| Temporal | What it shows |
|---|---|
| Activity bottleneck | One poller against 40 wf/s: the activity backlog grows, S2S latency explodes |
| Calm seas | The healthy baseline: everything sync-matches, nothing queues |
| Fan-out | Each workflow spawns K children, multiplying activity load |
| Load drop, slow recovery | The load falls but the backlog tail outlives it |
| Outage and recovery | A fault window + exponential backoff: retries damp, then recover |
| Retry storm | Half the workflows fail: attempts per start is the amplification |
| Steady load | Sustained arrivals reach a steady state |
| Dispatch throttle | Arrivals outrun a token bucket: linear backlog growth and head age |

| Tasqueue | What it shows |
|---|---|
| Job chain | OnSuccess chains: four sequential handler attempts per chain |
| Flaky handler | 40% failures with three retries: hidden retry cost |
| Job group | Five-member groups that join only if every member succeeds |
| Hello, job | The smallest possible worker-pool run |
| Worker overload | 100 jobs, two workers, 50 ms each: bounded drain rate |
| Poison pill | Every attempt fails; OnError spawns cleanup work |
| Scheduled arrivals | Periodic bursts: saw-tooth backlog between ticks |

## Why determinism matters

Randomness in a queueing simulation is usually a debugging tax: a surprising
result may be a bug or may be the seed. Here the simulation is single-goroutine,
pump-driven, and all randomness comes from named, seeded streams. The same
configuration and seed produce the same events in the same order, and the same
monitor digest. Results become reproducible experiments:

```
seed 42, dispatch_rate=5  →  digest counters[5]{...} gauges[11]{...}
seed 42, dispatch_rate=5  →  digest counters[5]{...} gauges[11]{...}   ✓ identical
seed 43, dispatch_rate=5  →  digest counters[5]{...} gauges[11]{...}   different world
```

That is also why the UI can animate freely: sampling the model is a pure read,
so attaching the visualization hook does not move the trace.

## How it is built

```
cmd/queuesim        CLI entry point
cli/                CLI: analyze, serve, list, run, export
spec/               declarative specs: types, Resolve, backend contract
spec/analyze        runs backends on a spec and cross-checks them
spec/simulate       compiles a spec into a simulation
analytic/           bounds, Jackson and MVA backends
ctmc/               CTMC solver and backend
experiment/         replications, confidence intervals, CSV export
validation/         spec files checked against every backend in CI
lab/                public scenario registry, run orchestration, JSON traces
internal/webui      HTTP API + embedded frontend (vanilla JS, no build step)
model/              modeling library: TaskQueue, Processor, Worker, Network, System
models/temporal     Temporal matching/history model
models/tasqueue     Tasqueue queue/worker model
godes/              deterministic simulation engine (vendored GoDES fork)
```

The engine runs a discrete-event core; the models drive it with a 1 ms pump
tick. `lab` runs a scenario, samples the live state every few ticks,
derives per-second rates, and returns one JSON document containing the trace,
summary metrics, observations, percentiles, annotations, and digest. The server keeps no
state: every response is the artifact.

See [docs/architecture.md](docs/architecture.md) for the data flow and the
determinism contract. The docs site's
[case studies](https://lawrathod.github.io/queuesim/docs/library/) describe the
mechanics each model reproduces.

## Bring your own model

A model is a `lab.Scenario`: metadata, knobs, charts, and a `Run` function
that builds the topology and returns a `lab.Run`. Register it before starting
the standard CLI, and the same `list`, `run`, `export`, and `serve` commands
work:

```go
func main() {
    lab.Register(myScenario)
    cli.Main()
}
```

[examples/custom-scenario](examples/custom-scenario/README.md) is the complete
worked example: an M/M/c queue with retries, its knobs and charts, and a
deterministic digest. The
[Go library docs](https://lawrathod.github.io/queuesim/docs/library/) cover
the model-building side, with [examples/](examples/) covering M/M/1, M/M/c,
a Jackson tandem, and machine repair.

## API

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/meta` | version, Go version, effective `DSTSEED` |
| `GET` | `/api/scenarios` | catalog: knobs, presets, chart and series metadata |
| `POST` | `/api/runs` | run `{scenario, seed, knobs}` synchronously; returns the full trace |
| `POST` | `/api/runs/sweep` | run one config across `count` seeds, return digests |
| `GET` | `/healthz` | liveness |

`POST /api/runs` is intentionally synchronous and self-contained; traces are
roughly 0.5–0.6 MB uncompressed and 7–26 KB gzipped (measured with
`queuesim export` across the catalog), and runs take tens to hundreds of
milliseconds. Two simulations may run concurrently; a third request gets
`429`.

## Status and limits

- These are **models**, not the systems themselves. Constants are pinned to
  the real server where the source defines one, calibrated where it does not,
  and labeled as such in the model packages. Use the dashboard for mechanism
  intuition, not as a benchmark.
- The pump is a fixed 1 ms cadence riding on a discrete-event scheduler.
  Results are cadence-dependent; a 60 s run costs 60,000 sweep iterations.
- The Temporal model reproduces task-queue mechanics (sync-match, spooling,
  poller scaling, sticky queues, shards, retries). It does not model the
  frontend RPC surface, visibility, or cluster membership.
- Web UI concurrency is capped at two runs by design; the CLI has no cap.

## Provenance

`godes/` is a source fork of the GoDES simulation engine (MIT, Copyright ©
2026 Prateek Rathod), vendored so this repository builds standalone with no
private module dependency. See [godes/README.md](godes/README.md) and
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Temporal and Tasqueue are trademarks of their respective owners. The models
here are independent, unofficial recreations for education.

## License

MIT — see [LICENSE](LICENSE).
