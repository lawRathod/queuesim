# M/M/1

One server, Poisson arrivals, exponential service. The program runs 20
independent 200 s replications and prints the M/M/1 formulas beside the 95%
confidence interval.

```bash
go run ./examples/mm1
```

## Expected output

```
M/M/1 queue: rho=0.80, mean service 100 ms
20 replications x 200 s, warm-up 20 s, root seed 2026

mean queue length         3.473  [    3.057,     3.888]       3.200  inside CI
mean wait (ms)          430.697  [  380.388,   481.005]     400.000  inside CI
mean system length        4.275  [    3.849,     4.701]       4.000  inside CI
mean sojourn (ms)       530.697  [  480.388,   581.005]     500.000  inside CI
throughput (1/ms)         0.008  [    0.008,     0.008]       0.008  inside CI
```

The formulas are `Lq = ρ²/(1-ρ)`, `Wq = ρS/(1-ρ)`,
`L = ρ/(1-ρ)`, and `W = Wq + S`, with service mean `S` and arrival rate
`λ = ρ/S`.

## Adapt it

- Change `rho`, `serviceMs`, `horizonMs`, `warmupMs`, or `replications` at the
  top of `main.go`.
- Keep the mean service time at 10 ms or more. Simulated time is whole
  milliseconds; shorter services are distorted.
- At `ρ = 0.8`, the queue length is sensitive to the realized arrival
  rate. A 1% high load draw moves `Lq` by about 5%. If the CI is too wide
  or the theoretical value sits at its edge, use a longer horizon. The
  validation suite uses 30 replications of 1000 s for this operating point.
- `Parameters` in `experiment.Config` is copied into `manifest.json`; add any
  knob you want the export to remember.
