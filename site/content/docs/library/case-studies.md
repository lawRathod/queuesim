---
title: Case studies
weight: 7
---

Two real systems, modeled with the same library and dashboard: Temporal's matching and history services, and Tasqueue's broker and polling workers. Both are library models because the mechanisms, not only the mean service times, are the question.

## Temporal: matching and history

Temporal routes workflow and activity tasks through matching queues to long-polling workers. The model reproduces the two services that decide that routing and the retry loop between them:

```text
load -> history: persist + transfer -> matching-wf -> workflow poller
     -> history: run workflow -> matching-act -> activity poller
     -> success: workflow task via sticky (when enabled)
        or via matching-wf -> complete
     -> failure: retry timer -> matching-act again
```

The model is built on [`model.System`](https://pkg.go.dev/github.com/lawRathod/queuesim/model#System) and exposes its own `Snapshot`, `Stats`, and monitor metrics. It is a runtime-mediated model: a per-tick runtime drives its bespoke matching and history components in a fixed order. The package is [`models/temporal`](https://pkg.go.dev/github.com/lawRathod/queuesim/models/temporal), and [`DefaultConfig`](https://pkg.go.dev/github.com/lawRathod/queuesim/models/temporal#DefaultConfig) sets the model's defaults, including the server-pinned 200 ms sync-match window.

| Mechanism | What the model does |
|---|---|
| Sync-match and spool | An add with a parked poller and a dispatch token is handed over immediately; otherwise it spools |
| Dispatch throttle | A token bucket caps matching dispatch at `DispatchRate`, with burst `DispatchBurst`; rate 0 is unlimited |
| Activity child partition | When `SyncMatchWindowMs` is below `ForwardReliableMinMs`, the child absorbs adds and can only leave through its own drain, `ChildDrainFraction × DispatchRate` when a dispatch rate is set; otherwise it forwards to the root |
| History shards | Each shard owns workflows by `ID % Shards` and holds transfer, timer, and reschedule queues |
| Retries | A failed activity waits out the retry policy and re-enters the matching queue through the timer path |
| Fan-out | A successful workflow can spawn `FanoutK` child activities, so activity adds become `(FanoutK + 1)` times the workflow rate |
| Load changes | `ArrivalRate2` takes over at `ArrivalSwitchMs`; a fault window can fail activities for a chosen fraction of workflow IDs |
| Sticky queues | When enabled, the post-activity workflow task returns to the same worker, with a fallback after `StickyFallbackMs` |
| Elastic pollers | When `PollerScaleMax` is above the configured fleet, a persistent backlog scales the active pollers toward that maximum |

### Reading the dashboard

![Dispatch throttle in the Temporal dashboard](../../../images/screenshot.png)

*The Dispatch throttle scenario: 20 workflows per second against a 5 per second dispatch bucket. The dashboard numbers are simulated.*

| Signal | Meaning |
|---|---|
| `matching-wf` depth | Workflow tasks waiting for a poller |
| `matching-act` depth, child depth | Activity tasks at the root and in the write partition |
| Parked pollers | Long-polls currently waiting, that is, idle capacity |
| In-flight | Workflow or activity executions currently running |
| Backlog head age | How long the oldest waiting task has waited |
| Attempts per start | Retry amplification; 1.0 means every workflow succeeded on its first attempt |
| Sync-match share | Fraction of tasks handed directly to a parked poller |
| Schedule-to-start latency | From a task entering matching to a poller taking it |

The **Outage and recovery** scenario in the dashboard is the quickest way to see the retry loop: failures open a window, retries back off, and the backlog drains after the window closes.

## Tasqueue: a broker and a polling fleet

Tasqueue is smaller: jobs enter a broker queue, workers poll on a cadence, run a handler, and complete, retry, or fail. The model uses one `model.Poller` with an in-flight budget of `Concurrency × NumWorkers`, a broker `TaskQueue`, and a runtime that advances the queue and dispatch side once per tick. The package is [`models/tasqueue`](https://pkg.go.dev/github.com/lawRathod/queuesim/models/tasqueue).

| Mechanism | What the model does |
|---|---|
| Broker | A capacity-full add is rejected and the job is terminal, counted by `RejectedAdds` |
| Dispatch buffer | Jobs drained from the broker wait for a poller take; the broker chart shows the pending queue and the dispatch buffer |
| Retries | A failed attempt is re-enqueued immediately, with no backoff, while the retry budget remains |
| Deadline | `MaxWaitMs` expires a waiting job; an expired job is terminal |
| Delivery drop | A drop consumes one retry but never reaches the handler, so it does not raise the handler-attempt count |
| Chains | `ChainLen` links jobs through `OnSuccess`; the chain completes at its tail and a failure aborts the rest |
| Groups | `GroupSize` fans out and joins only if every member succeeds; one failure fails the group |
| OnError | A terminal failure enqueues `OnErrorJobs` cleanup jobs |
| Scheduled work | `ScheduleEveryMs` adds a periodic burst on top of the initial one |

`DefaultConfig().MaxRetries` is 0. The real server declares `defaultMaxRetry = 1`, but its `NewJob` and `DefaultMeta` never read it, so a bare `JobOpts{}` carries `MaxRetry` 0 and the first handler error is terminal. The model pins that effective default.

### Reading the dashboard

| Signal | Meaning |
|---|---|
| Broker and dispatch depth | Jobs waiting to be executed |
| Handler in-flight | Workers currently executing |
| Attempts per start | Handler attempts per job started; chain steps inflate it by design |
| Enqueue to completion latency | End-to-end latency, including retries and chain steps |
| Retried and failed rate | Failure pressure over time |

## Honesty notes

- The dashboard's numbers are simulated, not measured from a live server.
- The pump's 1 ms cadence is a modeling choice; results depend on it.
- The Tasqueue broker rejects an add at capacity where the real in-memory broker blocks the producer.
- A dropped Tasqueue delivery consumes a retry in the model; the real server increments `Retried` only after a handler error or timeout.
- Both package docs record which constants are server-pinned or calibrated, and which behaviors deliberately diverge.

The [library index](../) explains the library both models build on. The [metrics page](../metrics/) covers the automatic monitor and the hooks that feed these dashboards.
