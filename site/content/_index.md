---
title: queuesim
layout: hextra-home
---

<div class="hx:mt-6 hx:mb-6">
{{< hextra/hero-headline >}}
  Declare a queueing network once.&nbsp;<br class="hx:sm:block hx:hidden" />Solve it five ways.
{{< /hextra/hero-headline >}}
</div>

<div class="hx:mb-12">
{{< hextra/hero-subtitle >}}
  Write a model as a JSON spec. queuesim answers it with operational bounds,&nbsp;<br class="hx:sm:block hx:hidden" />product-form theory, a Markov chain and simulation, and flags any answers that disagree.
{{< /hextra/hero-subtitle >}}
</div>

<div class="hx:mb-6">
{{< hextra/hero-button text="Build your first model" link="docs/start/first-model/" >}}
</div>

<div class="hx:mt-6"></div>

{{< hextra/feature-grid >}}
  {{< hextra/feature-card title="One spec, five backends" subtitle="Bounds, Jackson networks, exact MVA, a CTMC and a deterministic simulator all read the same file." link="docs/backends/" >}}
  {{< hextra/feature-card title="Cross-checked answers" subtitle="Exact values must agree, fall inside bounds, and fall inside simulated confidence intervals. Disagreements are flagged." link="docs/trust/cross-checks/" >}}
  {{< hextra/feature-card title="Refusals that name the problem" subtitle="A backend that can't solve a model says which station or class stops it, instead of returning a wrong number." link="docs/backends/" >}}
  {{< hextra/feature-card title="Reproducible" subtitle="Seeded, single-threaded simulation. The same spec and seed give the same numbers on every machine." link="docs/trust/determinism/" >}}
  {{< hextra/feature-card title="Validated" subtitle="Fourteen textbook models, from M/M/1 to multiclass closed networks, run through every backend in CI." link="docs/trust/validation/" >}}
  {{< hextra/feature-card title="A Go library beyond specs" subtitle="Retries, polling, fan-out and other mechanisms a spec can't express are a Go program away." link="docs/library/" >}}
{{< /hextra/feature-grid >}}
