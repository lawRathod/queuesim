---
title: Command line
weight: 1
---

`queuesim` has six subcommands: `serve`, `list`, `run`, `export`, `analyze` and `version`. This page lists every flag each one accepts. The page is checked by a test against the command definitions, so a new flag fails the test until it is documented here.

## Global behaviour

Running `queuesim` with no arguments starts `serve`. `serve` also has the alias `web`. `version` has the aliases `-version` and `--version`; `help`, `-h` and `--help` print the top-level usage.

A command that cannot start exits with status 2 for a usage error and status 1 for a runtime error. `analyze` also exits with status 1 when its report contains a cross-check flag. A backend refusal is not a flag; the backend is listed under `not run` and the command can still exit 0.

## serve

Starts the interactive dashboard and blocks until Ctrl-C or SIGTERM. The default address is loopback only.

```sh
queuesim serve -addr 127.0.0.1:8080 -open
```

| Flag | Type and default | Meaning |
|---|---|---|
| `-addr` | string, `127.0.0.1:8080` | Listen address. Use `0.0.0.0:8080` to accept connections from other hosts. |
| `-open` | bool, `false` | Open the dashboard in the default browser on startup. |

The banner prints the dashboard URL and the scenario API URL. The server keeps no state between runs.

## list

Lists the registered scenarios, grouped by model.

```sh
queuesim list
```

`list` has no flags.

## run

Runs one scenario once and prints a summary: metrics, percentiles, the digest, wall time and simulated time.

```sh
queuesim run -scenario throttle
queuesim run -scenario retry-storm -set retry_max_attempts=8 -seed 42
```

| Flag | Type and default | Meaning |
|---|---|---|
| `-scenario` | string, required | Scenario ID from `queuesim list`. |
| `-seed` | int64, `-1` | Run seed. `-1` means the scenario's default seed; a value of 0 or more overrides it. |
| `-set` | string, empty | Comma-separated knob overrides, such as `arrival_rate=20,pollers_act=1`. |
| `-json` | bool, `false` | Print the full run document as JSON instead of the summary. |

A missing scenario stops with `queuesim: -scenario is required (see: queuesim list)` and status 1. A malformed override is rejected with status 1.

## export

Runs one scenario once and writes the full trace as JSON. The trace contains the timeline, observations, percentiles and digest.

```sh
queuesim export -scenario outage -o trace.json
```

| Flag | Type and default | Meaning |
|---|---|---|
| `-scenario` | string, required | Scenario ID from `queuesim list`. |
| `-seed` | int64, `-1` | Run seed. `-1` means the scenario's default seed. |
| `-set` | string, empty | Comma-separated knob overrides. |
| `-o` | string, empty | Output file. Empty writes the JSON to stdout. |

On success with `-o`, the command prints `wrote <file> (<bytes> bytes)`.

## analyze

Solves a declarative spec with every backend that accepts it, prints the answers side by side and cross-checks them.

```sh
queuesim analyze examples/specs/web-tier.json -truncation 30
queuesim analyze examples/specs/web-tier.json \
  -set rate=0.02 -backends bounds,jackson
queuesim analyze examples/specs/mm1k.json -backends ctmc,simulate -json
```

The spec path may come before or after the flags. A path is required; a missing path prints `queuesim analyze: a spec file is required` plus `usage: queuesim analyze SPEC.json [flags]` and exits 2.

| Flag | Type and default | Meaning |
|---|---|---|
| `-set` | string, empty | Comma-separated parameter overrides, such as `rate=0.01,app_servers=3`. Every name must exist in the spec's `parameters`. |
| `-backends` | string, empty | Comma-separated backend list. Empty runs all five in the order `bounds,jackson,mva,ctmc,simulate`. An unknown name is an error listing the valid names. |
| `-seed` | int64, `1` | Root seed for the simulator. Each replication derives its seed from this value. |
| `-reps` | int, `0` | Simulation replications. `0` means 30. |
| `-confidence` | float64, `0` | Two-sided confidence level for simulated intervals. `0` means 0.95; the value must be between 0 and 1. |
| `-horizon` | float64, `0` | Simulation horizon in the spec's time unit. `0` targets about 20,000 completions at the reference point, capped at 1,000,000 ms. |
| `-warmup` | float64, `0` | Simulated warm-up to discard. `0` means one tenth of the horizon. It must be below the horizon. |
| `-truncation` | int, `0` | Maximum tasks held at each unbounded station reached by an open class in the CTMC. `0` refuses such a spec instead of truncating it. |
| `-max-states` | int, `0` | CTMC state-space cap. `0` means 1,000,000. |
| `-tol` | float64, `1e-6` | Relative tolerance for exact comparisons and interval edges. `0` restores the default. |
| `-json` | bool, `false` | Print the report as JSON instead of the table. |

`-backends` runs the named backends in the order you give. `-json` keeps full precision; the text table rounds to six significant digits. The JSON format is described in [Measures](../measures/).

## version

Prints the version, Go version, operating system and architecture.

```sh
queuesim version
```

`version` has no flags. `-version` and `--version` are aliases.

## Exit status

| Status | Meaning |
|---|---|
| 0 | The command finished and `analyze` found no cross-check flags. |
| 1 | A runtime error, an invalid spec, a missing required scenario, or at least one `analyze` flag. |
| 2 | A usage error: unknown command, missing spec path, or an undefined flag. |

A backend that refuses a spec is reported under `not run` and does not by itself change the exit status. See [Cross-checks](../../trust/cross-checks/) for the flag rules.
