---
title: Trusting results
weight: 5
---

queuesim does not just return a number. It returns a number with a kind, refuses models a backend cannot solve, and compares every pair of answers for the same measure. This section explains those checks and the places where a result is approximate.

## Pages

- [Cross-checks](../trust/cross-checks/) explains the comparison rules, the `FLAG` format and exit status 1.
- [Confidence](../trust/confidence/) explains why about one exact-against-simulation comparison in twenty misses at 95%, and when to lengthen a run.
- [Determinism](../trust/determinism/) covers seeds, substreams and the replication seeds derived from `-seed`.
- [Validation suite](../trust/validation/) lists the 14 cases checked against theory and shows how to add one.
- [Known limits](../trust/limits/) lists what queuesim does not model, from the millisecond clock to fork-join.
