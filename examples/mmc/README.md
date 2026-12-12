# M/M/c

Four exponential servers sharing one waiting line. The program runs 20
independent 200 s replications and prints Erlang C values beside the 95%
confidence interval.

```bash
go run ./examples/mmc
```

## Expected output

```
M/M/4 queue: rho=0.80, mean service 100 ms, offered load a=3.20
20 replications x 200 s, warm-up 20 s, root seed 2026

Erlang C wait probability 0.5964

mean queue length         2.438  [    2.184,     2.693]       2.386  inside CI
mean wait (ms)           76.501  [   68.389,    84.612]      74.554  inside CI
mean system length        5.639  [    5.363,     5.915]       5.586  inside CI
mean sojourn (ms)       176.501  [  168.389,   184.612]     174.554  inside CI
throughput (1/ms)         0.032  [    0.032,     0.032]       0.032  inside CI
```

With `c` servers, offered load `a = λS`, and Erlang C `C(c,a)`,
the closed forms are `Wq = C(c,a) S/(c-a)`, `Lq = λWq`,
`L = Lq + a`, and `W = Wq + S`. This example uses `c = 4` and
`a = 3.2`.

## Adapt it

- Change `servers`, `rho`, `serviceMs`, `horizonMs`, or `replications` at the
  top of `main.go`. Keep `offered = rho * servers < servers`, or the waiting
  line grows without bound.
- `Budget: servers` is the server pool; the processor's input buffer is the
  shared waiting line.
- `ServiceSrc` names the exponential-service substream. Give every stochastic
  draw site its own name.
- For a harder case, raise `rho` toward 1 and watch the CI widen. Add
  replications or simulated time rather than narrowing the comparison.
