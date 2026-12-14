# Prompt for a fresh session

Copy everything in the block below.

---

In `~/Documents/Personal/mini-cleanup` (a Go TUI disk cleaner I wrote), add a
non-interactive `--json` report mode.

Read `docs/superpowers/handover/2026-09-08-json-report-mode.md` first — it has
the agreed design, the JSON schema, where the code should go, the tests to
write, and the acceptance criteria. Follow it.

Two things before you touch anything:

1. `git status` is dirty and the changes are complete, passing work from Sep 3
   (the field-findings implementation plus its untracked spec). Do NOT discard
   them — no `git checkout .`, `git stash`, or `git reset --hard`. Commit them
   as their own commit first if that keeps things clean, then build the new
   feature on top.
2. Run `go test ./...` and confirm it is green before starting, so you know any
   later failure is yours.

Why this exists: the TUI is the only interface, so the tool dies with
`could not open a new TTY` over SSH, in CI, or from a script — which is exactly
when a disk audit is most useful. `--json` should scan, print one JSON document
to stdout, and exit, never cleaning anything and never constructing the TUI or
the cleaner.

When it works, verify it for real against my Mac mini over SSH, which is the
case that motivated it:

    scp <arm64 binary> danielsunarjo@192.168.18.202:/tmp/mini-cleanup
    ssh danielsunarjo@192.168.18.202 '/tmp/mini-cleanup --json --path ~ --min-size 500M' | jq '.totals'

Build with `GOARCH=arm64` or confirm `go env GOARCH` says `arm64` — an x86_64
binary fails on the mini with `bad CPU type in executable`.

---
