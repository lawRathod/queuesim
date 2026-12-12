---
title: Validation suite
weight: 4
---

`go test ./validation` runs every backend on 14 spec files with fixed seeds and asserts that the answers agree. It also pins the exact list of backends that solve each case and the exact number of cross-checks, so a backend that starts refusing or a measure that disappears fails the test.

## The 14 cases

The table is read from `validation/suite_test.go`. `Comparisons` is the number the test expects from `analyze.Compare`, including any theory result added by the test.

| Case | Model | Backends that solve it | Comparisons |
|---|---|---|---|
| `mm1-rho05` | M/M/1, \(\rho=0.5\), mean 100 ms | `bounds`, `jackson`, `ctmc`, `simulate` | 27 |
| `mm1-rho08` | M/M/1, \(\rho=0.8\), mean 100 ms | `bounds`, `jackson`, `ctmc`, `simulate` | 27 |
| `mmc-erlangc` | M/M/4, \(\rho=0.8\), Erlang C | `bounds`, `jackson`, `ctmc`, `simulate` | 27 |
| `md1` | M/D/1, \(\rho=0.8\), deterministic 100 ms | `bounds`, `simulate`, `theory` | 7 |
| `jackson-tandem` | two FCFS stations in series, exponential, \(\rho=0.8\) each | `bounds`, `jackson`, `ctmc`, `simulate` | 42 |
| `machine-repair` | 10 machines, 2 repairers, MTBF 1000 ms, MTTR 100 ms | `bounds`, `mva`, `ctmc`, `simulate` | 33 |
| `mm1-feedback` | M/M/1 with Bernoulli feedback, \(p=0.5\) | `bounds`, `jackson`, `ctmc`, `simulate` | 27 |
| `web-tier` | open network `lb → app → db → app`, 8 requests/s | `bounds`, `jackson`, `ctmc`, `simulate` | 57 |
| `multiclass-mg1` | two-class M/G/1 FCFS, exponential means 50 and 150 ms | `bounds`, `simulate`, `theory` | 13 |
| `mg1-uniform` | M/G/1 FCFS, uniform service on [50, 150] ms | `bounds`, `simulate`, `theory` | 7 |
| `mm1k` | M/M/1/K, \(K=5\), offered \(\rho=0.8\) | `ctmc`, `simulate` | 7 |
| `mmc-loss` | Erlang loss M/M/3/3, offered load 2 | `ctmc`, `simulate` | 7 |
| `central-server` | 20 users, think 5 s, CPU 20 ms, two disks | `bounds`, `mva`, `ctmc`, `simulate` | 57 |
| `two-class-closed` | two closed classes, populations 2 and 3, two stations | `mva`, `ctmc`, `simulate` | 54 |

The suite uses 0.999 confidence for the simulator. The cases are independent and run in parallel. Every case fixes its seed, replication count, horizon, warm-up and, where the CTMC needs it, truncation. A rerun sees the same draws.

## Theory results

M/D/1, uniform-service M/G/1 and two-class M/G/1 have no exact backend in queuesim. The test adds a `theory` result of kind `exact` computed from the closed forms and includes it in the comparison. That result reports queue length and response time, not throughput or utilization, which is why those cases have fewer comparisons.

### M/D/1

{{< spec "validation/md1" >}}

For deterministic service, \(E[S^2] = S^2\). The Pollaczek-Khinchine mean wait is

\[ W_q = \frac{\lambda E[S^2]}{2(1-\rho)} = \frac{\rho S}{2(1-\rho)}, \]

and a task's mean time in the system is \(W = W_q + S\). Little's law gives \(L = \lambda W\). At \(\lambda = 0.008\), \(S = 100\) and \(\rho = 0.8\), the test checks \(W_q = 200\) ms, \(W = 300\) ms and \(L = 2.4\).

### M/G/1 with uniform service

{{< spec "validation/mg1-uniform" >}}

For uniform service on \([a,b]\), the mean is \((a+b)/2\) and the second moment is

\[ E[S^2] = \frac{(b-a)^2}{12} + \left(\frac{a+b}{2}\right)^2. \]

Pollaczek-Khinchine gives the same \(W_q = \lambda E[S^2] / (2(1-\rho))\), then \(W = W_q + E[S]\). On \([50,150]\), \(E[S^2] = 10833.3\) ms², so at \(\rho=0.8\) the test checks \(W_q = 216.667\) ms, \(W = 316.667\) ms and \(L = 2.53333\).

### Two-class M/G/1, FCFS

{{< spec "validation/multiclass-mg1" >}}

An arrival is class \(c\) with probability \(\lambda_c/\lambda\), so the mixed second moment is

\[ E[S^2] = \sum_c \frac{\lambda_c}{\lambda} E[S_c^2], \]

with \(E[S_c^2] = 2 \bar S_c^2\) for exponential service. FCFS makes the mean wait \(W_q\) the same for both classes, so \(W_c = W_q + \bar S_c\) and \(L_c = \lambda_c W_c\). With rates 0.004 and 0.002, means 50 and 150, \(\rho = 0.5\), \(E[S^2] = 18333.3\) ms², \(W_q = 110\) ms, \(W_a = 160\) ms, \(W_b = 260\) ms, \(L_a = 0.64\) and \(L_b = 0.52\).

## Add a case

1. Write the spec as `validation/testdata/<name>.json`. Use `"$name"` parameters for anything you may override later.
2. Add a `suiteCase` to `cases` in `validation/suite_test.go` with `name`, `seed`, `replications`, `horizon`, `warmup`, `truncation`, the exact `backends` list and the expected `comparisons`.
3. List backends in `analyze.Backends` order: `bounds`, `jackson`, `mva`, `ctmc`, `simulate`. Leave out a backend that refuses; the test asserts the exact list.
4. If the case needs a closed form that no backend provides, add a `theory` function with signature `func(*spec.Resolved) *spec.Result` and include its measures in the expected comparison count.
5. Run the case, check that it reports 0 flags, then set `comparisons` to the count the test prints.

```sh
go test -run 'TestSpecSuite/<name>' -v ./validation
```

The test runs each case in parallel and prints the backends and comparison count. If a backend starts refusing, the failure prints its refusal. If a comparison fails, it prints every flag with both answers, their kinds, and the full interval endpoints.

Do not choose a seed because it makes a case pass. Choose the horizon and replication count from the precision the case needs, then fix the seed. A high-utilization case needs a longer horizon more than it needs more replications.

## Run the suite

```sh
go test -v ./validation
```

The CI job runs the same command with a 600 second timeout, separately from the unit tests. The suite is CPU bound and runs its cases concurrently, so a machine with fewer cores takes longer.

## What the suite does not cover

The suite checks that backends agree on the models they share. It does not prove that a spec matches the real system, and it cannot cover features a backend refuses. [Known limits](../limits/) lists those features. The [cross-check rules](../cross-checks/) explain what agreement means and what a flag reports.
