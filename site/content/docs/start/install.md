---
title: Install
weight: 1
---

queuesim is one Go binary with no runtime dependencies. You need [Go 1.25](https://go.dev/dl/) or newer to install it.

```sh
go install github.com/lawRathod/queuesim/cmd/queuesim@latest
queuesim version
```

To work from a checkout instead, which also gives you the example specs:

```sh
git clone https://github.com/lawRathod/queuesim
cd queuesim
go run ./cmd/queuesim analyze examples/specs/web-tier.json
```

The commands in these docs write `queuesim`. From a checkout, use `go run ./cmd/queuesim` in its place.
