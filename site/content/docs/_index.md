---
title: Overview
weight: 1
---

queuesim analyzes queueing networks. You describe a network once as a JSON spec, and `queuesim analyze` solves it with every backend that accepts it, prints the answers side by side, and flags any pair that disagrees.

## Who it is for

Researchers and engineers who know queueing theory and want answers they can trust: an exact value where theory gives one, an interval where it doesn't, and a check that the two agree. You don't need to know Go to use specs. The [Go library](library/) is there for models a spec can't express.

## What you get from one spec

| Backend | Answer | Accepts |
|---|---|---|
| [`bounds`](backends/bounds/) | intervals | open networks, or one closed class; any service distribution |
| [`jackson`](backends/jackson/) | exact | open product-form networks |
| [`mva`](backends/mva/) | exact | closed product-form networks |
| [`ctmc`](backends/ctmc/) | exact | small models, including Erlang and hyperexponential service, capacities, priority and multiclass FCFS |
| [`simulate`](backends/simulate/) | confidence interval | FCFS networks with any service distribution |

[Which backend answers my model](backends/) has the full table of what each backend accepts.

## When to use something else

queuesim covers classical queueing networks and simulation. Other tools go further in directions it doesn't:

- **[JMT](https://jmt.sourceforge.net/)** (Java Modelling Tools) has a graphical editor, many more exact and approximate solvers, fork-join and finite-capacity regions. Use it if you want a GUI or a solver queuesim lacks.
- **[PRISM](https://www.prismmodelchecker.org/)** checks temporal-logic properties of Markov models. Use it for questions like "the probability the queue overflows within 10 s", which a steady-state backend can't answer.
- **[godes](https://github.com/agoussia/godes)** is a general discrete-event simulation library for Go. Use it to simulate processes that aren't queueing networks. queuesim's engine is derived from it.
- **[SimPy](https://simpy.readthedocs.io/)** is the same idea in Python.

queuesim's distinguishing features are the single spec read by several backends, the automatic cross-checks, and refusals that name the feature a backend can't handle. Its [known limits](trust/limits/) page lists what it doesn't do.
