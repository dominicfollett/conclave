# conclave

Deploy small stateful apps to a Raspberry Pi (or any single Linux box) as single,
portable, **code-plus-state bundles**.

**Built/Building with Claude**

## The idea

Normally code and production state live apart: artifacts flow one way (dev →
prod), and prod state is a one-way accumulation you guard and never pull back.
conclave deliberately inverts that for small apps. The **bundle** — application
code *plus its live database* — is one artifact that round-trips:

```
edit on laptop → pack → load on server (runs) → eject (with its data) → open on laptop → edit → ...
```

This is the Smalltalk / Lisp-machine *image* model applied to Unix services: the
thing you snapshot and resume is code + state together, not source you recompile
against a separate database.

The consequence we want: production data automatically *is* the dev fixture —
always current, no seed-data ceremony. You test a migration once, against exactly
the rows it will hit.

Tight coupling between code and state is intentional and acceptable at this
scale. Prior art evaluated and moved past: Sandstorm grains, balena, Fly Machines.

## The bundle

A `*.conclave` file is a self-contained Incus **export** tarball:

- the container **root filesystem** — sealed; never edited on the laptop
- **`/app`** — a git repo holding the code; commit history travels *inside* the bundle
- **`/data`** — the live state, primarily a SQLite file
- **`/etc/conclave/manifest.yaml`** — the contract the runner reads: port, limits, pre-eject hook

Two history mechanisms, one physical artifact: **git for code**, **bundle
retention for state**.

## The single binary

One static Go binary, **both** server and client, selected by subcommand. Same
download on both machines.

```
conclave server            # the daemon on the Linux box; talks to local incusd
conclave connect <host>    # pair with a server
conclave ls                # list apps on the paired server
conclave load <bundle>     # import + start on the server
conclave eject <name>      # capture to a local bundle, then remove from the server
conclave backup <name>     # same capture path, but the app keeps serving
conclave open <bundle>     # explode to ./<name>/ (app/ + data/) — no Incus needed
conclave pack <name>       # splice edited ./<name>/ back into the bundle
```

**The laptop never requires Incus.** `open`/`pack` operate directly on the tarball.

## Hard invariants

These protect your only copy of production data.

- **Eject is non-destructive.** pre-eject hook → stop → export → retain last N on
  the host → stream to the laptop → *only then* delete the instance. Never delete
  the sole copy of state to save space.
- **Exactly one live, editable copy at a time.** Ejected to the laptop ⇒ the
  server is not serving it.
- **Capture is stop-then-export**, never live checkpointing. Stop cleanly, hook first.
- **State strictly under `/data`; code strictly under `/app`.**

## Status

**Not usable yet** — the subcommands above dispatch but are stubs.

Done: manifest parsing, CLI scaffold, a development host, and the round-trip
premise validated by hand end to end — export → delete → import keeps state
intact, and a laptop-side code edit plus a migration redeploy cleanly against
preserved data. The export tarball layout is recorded from a real bundle and
fixtured for testing. Runner daemon and client verbs are next.

Design brief, build plan and host runbooks are kept outside the repository.

## Requirements

- A single Linux box running [Incus](https://linuxcontainers.org/incus/) — Pi 5,
  x86 mini PC, or a small cloud VM. Developed against 7.2, standalone (not cluster
  mode), **system containers** rather than ephemeral OCI app containers.
- Go 1.22+ to build. The laptop needs neither Incus nor Linux.
- Bundles are **architecture-locked** — an arm64 bundle will not start on an amd64
  host. Pick one architecture and stay on it.

## License

Apache-2.0. See [LICENSE](LICENSE).
