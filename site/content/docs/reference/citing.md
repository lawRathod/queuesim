---
title: Citing
weight: 3
---

If queuesim supports published work, cite the software and the repository. The repository root has a `CITATION.cff`, so GitHub's “Cite this repository” button produces the same entry.

## BibTeX

```bibtex copy Copy BibTeX
@software{queuesim,
  author  = {Prateek Rathod},
  title   = {queuesim},
  year    = {2026},
  url     = {https://github.com/lawRathod/queuesim},
  license = {MIT}
}
```

## CITATION.cff

The [CITATION.cff](https://github.com/lawRathod/queuesim/blob/main/CITATION.cff) file at the repository root describes the software for GitHub and other citation tools:

```yaml
cff-version: 1.2.0
message: "If you use queuesim in your research, please cite it as below."
title: queuesim
type: software
authors:
  - family-names: Rathod
    given-names: Prateek
repository-code: "https://github.com/lawRathod/queuesim"
url: "https://github.com/lawRathod/queuesim"
license: MIT
abstract: >-
  Declarative queueing networks solved with operational bounds,
  Jackson networks, MVA, a CTMC and simulation, with cross-checks
  between the answers.
keywords:
  - queueing theory
  - queueing networks
  - discrete-event simulation
  - Go
```

The author is Prateek Rathod. The title is `queuesim`. The type is `software`. The license is MIT, from the repository's [LICENSE](https://github.com/lawRathod/queuesim/blob/main/LICENSE).

If you cite a specific run, include the commit and the options that produced it. A spec, a seed and a queuesim version are enough to reproduce the numbers; see [Determinism](../../trust/determinism/).
