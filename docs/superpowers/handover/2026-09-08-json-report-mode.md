# Handover: non-interactive `--json` report mode

Date: 2026-09-08
Status: **not started** — design agreed, no code written
Repo: `~/Documents/Personal/mini-cleanup`

## Read this first: the repo has uncommitted work

`git status` is dirty and **none of it should be discarded**:

- 9 modified files (`internal/clean`, `internal/rules`, `internal/scan`,
  `README.md`, `CONTRIBUTING.md` + their tests) — this is the *complete,
  passing* implementation of the Sep 3 field-findings work
- untracked `docs/superpowers/specs/2026-09-03-field-findings-design.md` —
  the spec that work implements, marked `Status: implemented`

`go test ./...` passes green on all packages as of this handover. **Do not run
`git checkout .`, `git stash`, or `git reset --hard`.** Committing this WIP
first is reasonable; destroying it is not.

## Why this feature

Discovered while trying to use the tool to diagnose a full disk on a headless
Mac mini over SSH. It cannot run at all:

```
$ ssh mini '/tmp/mini-cleanup --path ~/Library --min-size 1G'
could not open a new TTY: open /dev/tty: device not configured
$ echo $?
1
```

The TUI is the only interface, so the tool is unusable over SSH, in CI, from a
script, or by an agent — exactly the situations where a disk audit is most
useful. The author already predicted this in the Sep 3 spec's "Not done":

> a non-interactive `--json` output mode, which would be useful for exactly
> this kind of session but is a separate feature

Note the exit code is already correct (`1` on that failure). There is **no
exit-code bug** — an earlier claim of one was a measurement error (`$?` was
reading `head`'s status through a pipeline). Nothing to fix there.

## Design

Add one flag:

```
--json    scan, write a JSON report to stdout, exit. No TUI, never cleans.
```

**Read-only by construction.** The `--json` path must not build a
`clean.Cleaner` or a `tea.Program` at all. `--json` combined with
`--permanent` is a mistake worth surfacing loudly: fail with a clear message
and a non-zero exit rather than silently ignoring one of them.

**stdout is JSON and nothing else** so it pipes into `jq` cleanly. Errors go to
stderr. No progress output — scanning `/` is slow, but a heartbeat on stdout
would corrupt the document, and keeping stderr quiet keeps the contract simple.

**Ordering reuses `findings.GroupAndSort`** (Safe → Review → Info, size-desc
within each group) so the JSON row order matches what the TUI shows. Same data,
same order, different renderer.

### Proposed shape

```json
{
  "tool_version": "dev",
  "generated_at": "2026-09-08T16:30:00+07:00",
  "scanned_path": "/Users/danielsunarjo",
  "min_size_bytes": 500000000,
  "totals": {
    "count": 42,
    "bytes": 48000000000,
    "human": "48.0 GB",
    "by_safety": [
      { "safety": "Safe",   "count": 18, "bytes": 45000000000, "human": "45.0 GB" },
      { "safety": "Review", "count": 4,  "bytes":  3000000000, "human": "3.0 GB"  }
    ]
  },
  "findings": [
    {
      "rule_id": "gitlab-runner-cache",
      "category": "CI",
      "path": "/Users/danielsunarjo/cache/edot/esuite",
      "size_bytes": 26000000000,
      "size_human": "26.0 GB",
      "items": 128431,
      "last_modified": "2026-08-04T09:12:00+07:00",
      "age": "untouched for 35 days",
      "safety": "Safe",
      "what": "GitLab runner job cache",
      "cost": "next CI job re-downloads dependencies",
      "protected": false
    }
  ]
}
```

Field notes:
- `rule_id` is `""` for unrecognized items — keep it, don't omit the key
- `age` uses `findings.Age(f.LastMod, now)`; it is `""` for unknown or
  recently-touched items, which is meaningful, so emit the empty string
- `last_modified` omitted (or `null`) when `f.LastMod.IsZero()`
- `protected` must be preserved — it is what marks findings the cleaner refuses
- `human` / `size_human` use `findings.HumanSize` (1000-based, Finder-matching)
  so the JSON agrees with the TUI rather than re-deriving units

### Where the code goes

- **New `internal/report/report.go`** — `Build(res scan.Result, meta Meta) Report`
  and `Encode(w io.Writer, r Report) error`. Put the DTO structs and their JSON
  tags here, not in `findings`, so the wire format can evolve without touching
  the shared model. This mirrors the existing layout (small internal packages,
  each with tests).
- **`cmd/mini-cleanup/main.go`** — add the flag and an early branch. The scan is
  already decoupled from the TUI (`scan.Scan` → `markProtected` → `doneCh` at
  `main.go:57-68`), so the branch calls `scan.Scan` synchronously with a no-op
  progress func and returns before `tea.NewProgram` at `main.go:94`.
  Keep `main.go` thin — it is currently 135 lines and should stay near that.

### Tests to write

Follow the existing style (table-driven, real temp dirs, no mocks):

- `Build` orders rows Safe → Review → Info, size-desc within a group
- totals and per-safety subtotals sum correctly; groups with no findings are
  omitted from `by_safety` (consistent with `GroupAndSort` omitting empty groups)
- empty finding set still produces a valid document with zeroed totals
- `LastMod.IsZero()` renders as omitted/null, not as year 0001
- `protected: true` survives the round trip
- `Encode` output unmarshals back into the same struct
- flag wiring: `--json --permanent` exits non-zero and writes to stderr
- the whole `--json` path runs with no controlling terminal (it does under
  `go test` already — assert it rather than assuming)

## Acceptance criteria

- [ ] `ssh mini 'mini-cleanup --json --path ~ --min-size 500M' | jq .` succeeds
      with no TTY
- [ ] stdout parses as a single JSON document; nothing else on stdout
- [ ] exit 0 on a successful scan
- [ ] `--json --permanent` exits non-zero with an explanatory message
- [ ] no `clean.Cleaner` or `tea.Program` constructed on the `--json` path
- [ ] TUI behaviour unchanged; `go test ./...` fully green
- [ ] `README.md` usage section documents the flag
- [ ] the `--json` bullet removed from "Not done" in
      `docs/superpowers/specs/2026-09-03-field-findings-design.md`, and a short
      design doc added under `docs/superpowers/specs/` per repo convention

## Out of scope

- Cleaning from `--json`. A `--yes`-style non-interactive delete is a separate,
  much riskier feature and deliberately excluded — the safety model in the
  README leans on the confirmation screen.
- Linux rules, the folder-size explorer for unknowns, brew tap (existing roadmap).
- Any change to the rule set or the safety classifications.

## Useful context from the session that produced this

Real numbers from the mini, as a sanity check for whatever the tool reports:

| Path | Size | Expected classification |
|---|---|---|
| `~/cache/edot/esuite` | 26 GB | Safe (GitLab CI cache) |
| `~/builds/JQD5e9CKG` | 16 GB | Safe (GitLab CI builds) |
| `~/Library/Developer/Xcode/Archives` | 6.8 GB | Review (dSYMs for shipped builds) |
| `~/Library/Developer/CoreSimulator` | 11 GB | Review (per-device) |
| `~/Library/Developer/Xcode/DerivedData` | 4.4 GB | Safe |
| `~/flocksight` | 14 GB | Info (user data, must never be suggested) |

The first two were deleted manually on 2026-09-08 and will have regrown, so
re-measure rather than trusting these figures.

Toolchain note: the author's Mac had an **x86_64 Go under an arm64 macOS**,
which made `go build` emit x86_64 binaries that die on the arm64 mini with
`bad CPU type in executable`. Fixed on 2026-09-08 (`mise uninstall/install
go@1.22.9` now resolves `darwin-arm64`); `go env GOARCH` should read `arm64`.
If a cross-machine copy fails again, check that first.
