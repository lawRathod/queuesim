---
title: ctmc
weight: 4
---

`ctmc` builds the continuous-time Markov chain of a queueing network and solves its stationary distribution exactly. It is the backend for Erlang and hyperexponential service, finite capacities, preemptive priority and multiclass FCFS queues with per-class service times, the cases the product-form solvers cannot take.

## What it accepts

- Open classes with Poisson (`exp`) arrivals, and closed classes with a `population` and `ref_station`.
- **FCFS stations** with any server count. Each visiting class may have `exp`, `erlang` or `hyperexp` service, with a different mean per class.
- **PS stations** with one server and per-class `exp`, `erlang` or `hyperexp` service.
- **Delay stations** (`servers: 0`) with per-class `exp`, `erlang` or `hyperexp` service.
- **Priority stations** with one server and exponential service, using a lower priority number for a higher priority class.
- A finite `capacity` on a station that only open classes visit.
- An open station without a capacity, when you pass `-truncation N`. The cap is then N tasks at that station.

It does not accept deterministic, uniform or lognormal service anywhere, including at delay stations, because those distributions have no finite phase representation. It also refuses LCFS-PR, multi-server PS, priority with non-exponential service, and a capacity on a station visited by a closed class.

## Example

An open class arrives at 40 per second. The CPU is a single FCFS server with Erlang-2 service of mean 20 ms, so its load is 0.8. Four jobs in five go to a PS disk with hyperexponential service of mean 15 ms and SCV 4; the rest leave. The disk has no capacity, so the run needs a truncation cap.

{{< spec "examples/backend-ctmc" >}}

```sh
queuesim analyze examples/specs/backend-ctmc.json -truncation 60 -backends bounds,ctmc
```

```text
backend-ctmc  (times in ms)

station  class  measure        bounds (bound)  ctmc (exact)
cpu      all    utilization    0.8             0.8
cpu      job    throughput     -               0.04
cpu      job    queue_len      -               3.2
cpu      job    response_time  -               80
io       all    utilization    0.48            0.48
io       job    throughput     -               0.032
io       job    queue_len      -               0.865694
io       job    response_time  -               27.0529
network  job    response_time  [32, ∞]         101.642
network  job    throughput     [0.04, 0.05]    0.04

cross-checks: 4 comparisons, 0 flagged
note (ctmc): truncation boundary: mass at the truncation boundary = 4.83651e-09 (probability any truncated station is full)
```

The CPU is an M/Erlang-2/1 queue at load 0.8. Its mean queue length is

\[ L = \rho + \frac{\rho^2(1+C_s^2)}{2(1-\rho)} = 0.8 + \frac{0.64 \times 1.5}{0.4} = 3.2, \]

and \(R = L/\lambda = 3.2/0.04 = 80\) ms. The chain reproduces both numbers. The disk is a PS station, but its arrivals are the departures of the Erlang CPU, not a Poisson stream, so the M/G/1-PS formula does not apply. The chain solves the two stations together and gives a mean visit time of 27.0529 ms and a queue length of 0.865694. The network response time is \(80 + 0.8 \times 27.0529 = 101.642\) ms.

The truncation cap is 60 tasks at each open station without a capacity. The note says the stationary probability that a truncated station is full is \(4.84 \times 10^{-9}\), so the cap removes a negligible amount of mass here. Raising `-truncation` lowers that number and costs states; lowering it raises the number.

A finite capacity replaces truncation and adds a `blocking` measure. The M/M/1/5 queue in `mm1k` has a capacity of five tasks, waiting plus in service:

```sh
queuesim analyze examples/specs/mm1k.json -backends ctmc
```

```text
mm1k  (times in ms)

station  class  measure        ctmc (exact)
q        all    utilization    0.728944
q        job    throughput     0.00728944
q        job    queue_len      1.86833
q        job    response_time  256.307
q        all    blocking       0.0888195
network  job    response_time  256.307
network  job    throughput     0.00728944

cross-checks: 0 comparisons, 0 flagged
```

The nominal load is \(0.008 \times 100 = 0.8\) Erlangs, but the capacity refuses 8.88% of attempts, so the carried throughput is \(0.008 \times (1 - 0.0888195) = 0.00728944\) per ms and the utilization is \(0.00728944 \times 100 = 0.728944\). The blocking measure is the fraction of attempts that found five tasks already at the station, counting both new arrivals and routed attempts.

## Method

**State.** The chain state is a tuple of local station states, concatenated in station order. Every transition is an external arrival, a phase change, or a service completion that routes or exits. The state space is enumerated breadth first from the initial state before the generator is solved.

**Counts and phases.** A single-class FCFS station stores its task count and one count per service phase. An Erlang-\(k\) task moves through \(k\) sequential phases, each at rate \(k/m\) for mean \(m\), so the total mean is \(m\) and the SCV is \(1/k\). A hyperexponential task starts in one of two competing exponential phases. The backend fits the mean and SCV with balanced means: branch 1 has probability

\[ p_1 = \frac{1+\sqrt{(c^2-1)/(c^2+1)}}{2} \]

and rate \(2p_1/m\), and branch 2 has probability \(1-p_1\) and rate \(2(1-p_1)/m\). Both branches have mean \(m/2\), and the result has SCV \(c^2\). The spec requires \(c^2 > 1\) for `hyperexp`.

**Ordered queues.** A multiclass FCFS station whose classes all have exponential service with the same mean keeps two counts per class, one for tasks in service and one for tasks waiting. Any other multiclass FCFS station keeps the queue in order: the task count, the class of each queued or in-service task, and the phase of each in-service task. The ordered form is exact for different means and for Erlang or hyperexponential service, but its state space grows with the number of task orderings. That is why the `MaxStates` error adds a note about queue order.

**PS and delay stations.** A PS or delay station keeps one phase count per class and phase. Its completion rate is the sum of the phase rates. A PS station divides that rate by the total number of tasks present, because one server shares its effort across all tasks. A delay station does not divide, so every task has its own server.

**Priority.** A priority station keeps one waiting count per class and the class currently in service. The lowest priority number is served first. An arrival that outranks the task in service preempts it: the serving task returns to its class queue and the new task starts service. A preempted task restarts its service when it runs again; with exponential service, restart and resume have the same distribution. Only one server and exponential service are accepted.

**Capacity and blocking.** A declared `capacity` is the largest number of tasks the station may hold, waiting plus in service. An external arrival that finds the station full is blocked and lost; a routed task that finds it full is lost too, except a task routed back to the station it just left, which always finds room because it released a slot. The `blocking` measure is the long-run fraction of attempts that were lost. It is reported only for stations with a declared capacity, not for stations capped by `-truncation`.

**Truncation.** `-truncation N` gives every station that an open class reaches without a declared capacity a cap of N tasks. A task from an open class that would exceed the cap is dropped. A closed task that meets a full truncated station is an error, because dropping it would shrink the closed population. The resulting chain is finite, but its stationary distribution is the distribution of the capped chain, not of the unbounded one. The `note` reports the probability that at least one truncated station is full:

> truncation boundary: mass at the truncation boundary = 4.83651e-09 (probability any truncated station is full)

A small value means the cap cut off little probability. The note is absent when no station is truncated. Truncation losses are not included in `blocking`; the boundary mass is the diagnostic for those losses.

**MaxStates.** State enumeration stops when the next new state would exceed `-max-states`, which defaults to 1,000,000. The run then stops with `ctmc: state space exceeds MaxStates=1000000`; an ordered FCFS queue appends `; queue order makes the state space grow exponentially`. Raise the cap for a larger model, or lower `-truncation` so the chain has fewer states.

**Solution.** The generator stores only off-diagonal transitions and derives each diagonal rate. `Stationary` applies Gauss-Seidel to \(\pi Q = 0\), then falls back to the uniformized power method if the sweeps do not reach the tolerance. Stationary probabilities are used directly: utilization is the mean number of busy servers divided by the server count, throughput is the mean completion rate, queue length is the mean number of tasks present, and response time is queue length divided by throughput.

`-truncation` and `-max-states` are described in [the CLI reference](../../reference/cli/). For a model too large for the state space, use [simulate](../simulate/).

## Using the solver directly

The `ctmc` package is usable without a spec. `New(n)` creates a generator with `n` states, `Add(from, to, rate)` adds an off-diagonal transition, and the diagonal is derived from the outgoing rates. `Stationary` returns the stationary distribution, `Transient(t, initial)` returns the distribution at time `t`, and `ExpectedReward(prob, reward)` returns \(\sum_i p_i r_i\).

This program builds an M/M/1 chain with room for three tasks, so states 0 to 3, births at rate 0.6 and deaths at rate 1.0. Its stationary distribution is \(\pi_i \propto 0.6^i\), and the mean number in the system is 0.904412.

```go
package main

import (
	"fmt"

	"github.com/lawRathod/queuesim/ctmc"
)

func main() {
	// M/M/1 with room for three: states 0..3, births at 0.6, deaths at 1.
	g := ctmc.New(4)
	for i := 0; i < 3; i++ {
		g.Add(i, i+1, 0.6)
		g.Add(i+1, i, 1.0)
	}

	sol, err := g.Stationary()
	if err != nil {
		panic(err)
	}
	fmt.Printf("stationary: %.6f %.6f %.6f %.6f\n",
		sol.Prob[0], sol.Prob[1], sol.Prob[2], sol.Prob[3])
	fmt.Printf("solver: %s, %d iterations, residual %.1e\n",
		sol.Method, sol.Iterations, sol.Residual)

	inSystem, err := ctmc.ExpectedReward(sol.Prob, []float64{0, 1, 2, 3})
	if err != nil {
		panic(err)
	}
	fmt.Printf("mean number in system: %.6f\n", inSystem)

	tr, err := g.Transient(1.0, []float64{1, 0, 0, 0})
	if err != nil {
		panic(err)
	}
	fmt.Printf("at t=1 from state 0: %.6f %.6f %.6f %.6f\n",
		tr.Prob[0], tr.Prob[1], tr.Prob[2], tr.Prob[3])
	fmt.Printf("transient: %d terms, discarded mass %.1e\n", tr.Iterations, tr.ErrorBound)
}
```

Save it as `main.go` in a directory inside the queuesim checkout and run `go run main.go`:

```text
stationary: 0.459559 0.275735 0.165441 0.099265
solver: gauss-seidel, 21 iterations, residual 4.1e-14
mean number in system: 0.904412
at t=1 from state 0: 0.680669 0.247139 0.060167 0.012026
transient: 123 terms, discarded mass 2.2e-181
```

`Transient` uses uniformization and truncates the Poisson series once the discarded tail is below \(10^{-14}\), so `Prob` sums to \(1-\text{ErrorBound}\). `ExpectedReward` accepts a probability vector that does not sum to one, which is useful after a truncated transient solve: the reward is then scaled by the retained mass.

## Measures

| Measure | Where | Meaning |
|---|---|---|
| `utilization` | each station with servers | mean busy servers divided by the server count |
| `throughput` | each station and class | mean completions per time unit |
| `queue_len` | each station and class | mean tasks present, waiting and in service |
| `response_time` | each station and class | queue length divided by throughput |
| `blocking` | each station with a declared capacity | lost attempts divided by all attempts |
| `response_time` | network, open class | total queue length divided by exit throughput |
| `response_time` | network, closed class | sum of visits times station response, over queueing stations |
| `throughput` | network, open class | sum of station throughput times exit probability |
| `throughput` | network, closed class | throughput at the reference station |

## Refusals

**Check refusals.**

| Refusal | Why | Try instead |
|---|---|---|
| `the ctmc needs Poisson (exp) arrivals, not erlang` | The CTMC builder injects external arrivals as a Poisson process. | `simulate` for a renewal arrival process |
| `capacity on a station visited by closed class "job" is not supported` | A closed population must not lose tasks, and a finite capacity can drop them. | Remove the capacity; the population already bounds the station |
| `ps needs one server (or servers 0 for a delay station)` | Multi-server PS is not implemented. | `bounds` for a utilization bound; `simulate` serves FCFS only |
| `priority needs one server` | The priority state layout holds one task in service. | One server, or `simulate` with FCFS |
| `priority needs exponential service (class "a" has det)` | The priority chain tracks only the serving class, not a phase. | Exponential service, or `simulate` |
| `lcfs-pr is not supported (want fcfs, ps, priority or a delay station)` | LCFS-PR is not implemented. | `bounds` for a mean-value bound |
| `discipline "xyz" is not supported` | The discipline is outside the four the spec accepts. `Resolve` normally catches it first. | Fix the discipline |
| `class "job" has no service distribution` | Every class visiting the station needs a service time. `Resolve` normally catches it first. | Add the service entry |
| `class "job" has det service; the ctmc needs exp, erlang or hyperexp` | Deterministic, uniform and lognormal distributions have no phase representation here. | `simulate` |

**Errors from `Solve`.**

| Error | Why | Try instead |
|---|---|---|
| `ctmc: refuses station q: open class "job" reaches it without a capacity; set Options.Truncation` | An open station with no capacity has infinitely many states. | `-truncation N`, or give the station a `capacity` |
| `ctmc: Options.Truncation must be >= 0` | A negative cap is meaningless. | Pass zero or a positive integer |
| `ctmc: state space exceeds MaxStates=1000000` | The reachable chain is larger than the cap. | Raise `-max-states`, lower `-truncation`, or use `simulate` |
| `ctmc: state space exceeds MaxStates=1000000; queue order makes the state space grow exponentially` | An ordered multiclass FCFS queue multiplies the states by task orderings. | Lower `-truncation`, raise `-max-states`, or use `simulate` |
| `ctmc: station "q": truncation 5 cannot hold closed class "job"` | The cap is smaller than a closed population that starts there. | Raise `-truncation` |
| `ctmc: station "q": truncation leaves no room for closed class "job"; increase Options.Truncation` | A closed task was routed to a truncated station that was full. | Raise `-truncation`, or remove the closed class from that station |
| `ctmc: station "q": ordered FCFS queue has no task bound` | The ordered queue has no capacity, no truncation and no closed population to bound it. | Give the station a capacity or a truncation cap |
| `ctmc: generator has no states` | The chain was built empty. | Report a spec that reached this state |
| `ctmc: every state is absorbing; no unique stationary distribution` | No state has an outgoing transition. | Give the chain a transition, or use `Transient` |
| `ctmc: power iteration did not converge in 2000000 iterations (residual ...)` | The fallback power method did not reach the tolerance. | Increase `-max-states` is not enough; simplify the model or use `simulate` |
| `ctmc: power iteration lost its probability mass at step ...` | Numerical failure in the fallback solver. | Simplify the model or use `simulate` |
| `ctmc: transition rate ... is not finite` | A generated rate overflowed or became NaN. | Check the service means and arrival rates |
| `ctmc: station "q" has no service for class "job"` | A route reached a station with no service entry for the class. | Add the service entry; `Resolve` normally catches it first |
| `ctmc: closed class "job" can leave station "q"` | A closed class routes to `sink`. | Remove the exit from the closed class |
| `ctmc: nil resolved spec` | The library caller passed no model. | Pass a resolved spec |
| `ctmc: station "q": service mean ... is not positive` | The service mean is zero, negative, NaN or infinite. | Use a positive finite mean |
| `ctmc: station "q": erlang service needs k >= 1` | Erlang service needs at least one phase. | Set `k` to a positive integer |
| `ctmc: station "q": hyperexp service needs scv > 1` | A hyperexponential fit needs SCV above 1. | Use `scv` above 1, or `exp` |
| `ctmc: station "q": service rate ... is not finite`; `ctmc: station "q": erlang service rate ... is not finite`; `ctmc: station "q": hyperexp service rates are not finite` | The mean is so small that the rate overflows, or a generated rate is not finite. | Use a larger service mean |
| `ctmc: station "q": service distribution "det" cannot be represented by phases` | The distribution has no finite phase representation. | `simulate` |
| `ctmc: station "q": missing service distribution` | A served class has no distribution. | Add one |
| `ctmc: station "q": discipline "xyz" is not supported` | The station model does not know the discipline. | Fix the discipline |
| `ctmc: station "q": ps needs one server` | An internal station layout check; `Check` reports the same case first. | Fix the discipline or server count |
| `ctmc: station "q": priority needs one server` | An internal station layout check; `Check` reports the same case first. | Use one server |
| `ctmc: station "q": priority needs exponential service` | An internal station layout check; `Check` reports the same case first. | Use exponential service |
| `ctmc: class 0 has no service at station "q"` | A closed task starts at a station with no service entry for its class. | Add the service entry; `Resolve` normally catches it first |
| `ctmc: class 0 cannot be added to station "q"` | The initial state cannot place a closed task. | Check the station layout and the class's ref station |
| `ctmc: state 3 transition to 4 has invalid rate -1` | A generated transition is not a valid rate. | Report the spec that produced it |
| `ctmc: response_time q/job is NaN` | A computed measure is NaN or infinite. | Report the spec that produced it |

The rows that mention a station, class or number print the offending value. The internal rows report a `Resolved` value that `Resolve` would not produce.

## References

- W. J. Stewart, *Introduction to the Numerical Solution of Markov Chains*, Princeton University Press, 1994.
- G. Bolch, S. Greiner, H. de Meer and K. S. Trivedi, *Queueing Networks and Markov Chains*, 2nd edition, Wiley, 2006.
