# Two-station tandem

Two single-server M/M/1 stations in series: a Poisson arrival stream feeds
station 1, and every completion at station 1 becomes an arrival at station 2.
Jackson's theorem says each station behaves like an independent M/M/1 queue in
steady state, so the totals are the sums of the two station values.

```bash
go run ./examples/tandem
```

## Expected output

```
Two-station Jackson tandem: each M/M/1 with rho=0.80 and mean service 100 ms
20 replications x 200 s, warm-up 20 s, root seed 2026

station 1 queue length      3.247  [    2.712,     3.783]       3.200  inside CI
station 2 queue length      2.916  [    2.491,     3.341]       3.200  inside CI
total queue length          6.163  [    5.421,     6.905]       6.400  inside CI
total wait (ms)           766.756  [  685.222,   848.290]     800.000  inside CI
mean system length          7.761  [    7.002,     8.520]       8.000  inside CI
mean sojourn (ms)         966.756  [  885.222,  1048.290]    1000.000  inside CI
throughput (1/ms)           0.008  [    0.008,     0.008]       0.008  inside CI
```

Each station is an M/M/1 with `S = 100` ms and `ρ = 0.8`:
`Lq = ρ²/(1-ρ) = 3.2` and `Wq = ρS/(1-ρ) = 400` ms per
station. The network totals are `Lq = 6.4`, `Wq = 800` ms,
`L = 8`, and `W = 1000` ms.

## Adapt it

- Change `serviceMs`, `rho`, `horizonMs`, or `replications` at the top of
  `main.go`.
- Add a third stage with `AddQueue` + `AddProcessor` + `Feed` + `Connect`. The
  total queue length and wait are the sums of the station values; the
  throughput is the same at every stable stage.
- A `Processor` sends each completed task to **every** output edge. The
  tandem relies on one edge per processor. If you add a second `Connect` for
  side work, the task is duplicated to both destinations. See
  [the routing section](../../docs/modeling.md#routing).
- Insert a `Network` with `DelayMs` between stages to model a WAN hop. The
  extra delay raises total sojourn but not the per-station queue lengths.
