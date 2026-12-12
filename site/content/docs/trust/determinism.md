---
title: Determinism
weight: 3
---

The same spec, the same options and the same `-seed` produce byte-identical output, while different seeds produce different samples; queuesim gets this from one root seed, named random substreams, and replication seeds derived from the root.

## Seeds

`queuesim analyze` has one root seed, set by `-seed`. Its default is 1. The simulator runs `-reps` independent replications, 30 by default.

Replication \(i\), counting from 0, does not use the root seed directly. It uses

```text
experiment.replication.<i>
```

as a substream name under the root. The seed is

\[ \text{seed}_i = \operatorname{int64}\bigl(\operatorname{FNV1a64}(\operatorname{root}, \text{“experiment.replication.}i\text{”})\bigr). \]

The conversion to `int64` preserves the bits, so a derived seed can be negative. For root 2026 the first five replication seeds are:

```text
3120506833914360375
3120505734402732164
3120509032937616797
3120507933425988586
3120502435867847531
```

The derivation is a pure function of the root and the name. It draws no random value and reads no clock, so the same root gives the same seeds in another process, on another machine, and after a restart. The mapping is frozen by a golden test; changing it would turn every archived run into a different experiment.

## Substreams

Inside one replication, every stochastic site draws from a named substream of that replication's seed. `Simulation.Substream(name)` derives the stream with the same FNV-1a function over the simulation seed and the name. Two different names give independent streams; the same name in two simulations with the same seed gives the same sequence.

The spec simulator uses these names:

| Draw site | Substream name |
|---|---|
| open-class arrivals | `spec.simulate.arrival.<class>` |
| service at a station for a class | `spec.simulate.service.<station>.<class>` |
| probabilistic routing at a station | `spec.simulate.route.<station>` |
| routing from `source` when it has several destinations | `spec.simulate.source.<class>.route` |

A class or station name is part of the stream name. Renaming `db` changes the service stream, even if every number in the spec stays the same. Reordering stations or classes does not by itself rename a stream, but it can change the order in which events are scheduled and drawn.

## The same run twice

Run the same simulation twice and compare the files:

```sh
queuesim analyze validation/testdata/mm1-rho08.json \
  -backends simulate -reps 5 -seed 7 > a.txt
queuesim analyze validation/testdata/mm1-rho08.json \
  -backends simulate -reps 5 -seed 7 > b.txt
sha256sum a.txt b.txt
```

```text
da75b6880f3f15963b668360b82931bc1786d32848609c47a1be590096aa0d38  a.txt
da75b6880f3f15963b668360b82931bc1786d32848609c47a1be590096aa0d38  b.txt
```

The hashes match. The run is deterministic even though the simulator uses several goroutines: `experiment.Run` gives each replication its own seed and simulation, and the results are collected in seed order, so parallel and sequential runs return the same per-replication values.

## What breaks determinism

Determinism means the same experiment. Changing any of these changes the experiment:

- **The root seed.** `-seed 8` derives different replication seeds.
- **The number of replications.** `-reps 10` uses ten derived seeds; the first five match a five-replication run, but the mean and interval use all ten.
- **The horizon or warm-up.** `-horizon` and `-warmup` change the simulated window and the observations inside it.
- **The confidence level.** `-confidence` changes the interval width, not the replication means.
- **The spec.** Parameters, distributions, routing, station and class names, and ordering all change the model or the streams.
- **The code.** A release that changes a sampler, the event order, or the measures changes output for the same seed. The seed fixes the random stream; it does not fix the code that consumes it.

A different seed is not a bug. It is a different sample from the same model. Do not search for a seed that makes a test pass; choose the horizon and replication count from the precision you need, and fix the seed so the run is repeatable.

Custom models built with the `model` and `lab` packages have the same contract, but they must follow it themselves: one simulation goroutine, no wall-clock time, no map iteration, no global random source, and every draw from a named substream. `experiment.Run` calls the model function once per replication, possibly concurrently, so each call must build fresh state.

## Where this lives

- `experiment.Seeds` derives the replication seeds and records them in `Result` and every export.
- `godes/core` implements `Simulation.Substream` and the stable seed derivation.
- `model/README.md` states the determinism rules for custom models.

The [confidence page](../confidence/) explains why a different seed can move a simulated answer inside its interval, and [Known limits](../../trust/limits/) lists where the simulator approximates the model even when the seed is fixed.
