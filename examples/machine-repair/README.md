# Machine repair

A finite population: 10 machines each fail after an exponential time-to-failure
while running, and 2 repairers each fix one machine at a time with an
exponential repair time. The model is a closed loop, not an open queue. A
completed lifetime sends a machine to the broken queue; a completed repair
sends it back to the life queue. All machines start up.

```bash
go run ./examples/machine-repair
```

## Expected output

```
Machine repair: 10 machines, 2 repairers, MTBF 1000 ms, MTTR 100 ms
40 replications x 400 s, warm-up 100 s, root seed 2026

mean queue length           0.142  [    0.137,     0.147]       0.143  inside CI
mean wait (ms)             16.165  [   15.265,    17.066]      15.902  inside CI
mean down machines          1.037  [    1.026,     1.047]       1.039  inside CI
mean down time (ms)       116.165  [  115.265,   117.066]     115.902  inside CI
throughput (1/ms)           0.009  [    0.009,     0.009]       0.009  inside CI
```

The analytic values come from the birth-death stationary distribution of the
number `n` of down machines. With `r = MTTR/MTBF`:

```text
p_n proportional to C(N,n) r^n             for n <= c
p_n = p_(n-1) (N-n+1) r / c                for n > c
```

Then `Lq = Σ(n-c)p_n` over n > c, `Ldown = Σ n p_n`, the failure
rate is `(N-Ldown)/MTBF`, and `Wq = Lq / failure rate`.
"Mean wait" here is the time a down machine waits for a free repairer; "mean
down time" includes the repair.

## Adapt it

- Change `machines`, `repairers`, `mtbfMs`, `mttrMs`, `horizonMs`, or
  `replications` at the top of `main.go`.
- Keep the mean repair time at 10 ms or more. The 1 ms simulation clock is a
  larger fraction of shorter repairs.
- The closed network has a long transient: it starts with every machine up and
  an empty repair queue. The example uses a 100 s warm-up. If you change
  `machines` or the repair load, check that the queue length is stable over
  the second half of the run, and lengthen the warm-up if it is not.
- Near 100% repair utilization the 1 ms service grid is amplified by
  queueing. See [the measured limits](../../docs/modeling.md#measured-limits)
  for numbers. The validated operating point is about 45% repair utilization.
