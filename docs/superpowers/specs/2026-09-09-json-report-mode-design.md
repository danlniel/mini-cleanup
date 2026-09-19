# Design: non-interactive `--json` report mode

Status: implemented
Date: 2026-09-09

## Where this came from

The tool could not run at all on a headless Mac mini over SSH, which is where
a disk audit is most wanted. Reproduced on 192.168.18.202 before writing any
code:

```
$ ssh mini '/tmp/mini-cleanup --path ~/Library --min-size 1G'
could not open a new TTY: open /dev/tty: device not configured
exit=1
```

The TUI was the only interface, so the tool was unusable over SSH, in CI, from
a script, or by an agent. The exit code was already correct; there was no
exit-code bug to fix. An earlier report of one was a measurement error, `$?`
reading a downstream command's status through a pipeline — a trap this session
hit again in zsh, where the array is `$pipestatus`, not bash's `$PIPESTATUS`.

## Problem — one renderer, hard-wired to a terminal

`main` built a `tea.Program` unconditionally, and constructing it is what opens
`/dev/tty`. The scan itself was already decoupled from the UI, so the data was
reachable; only the rendering was not.

**Decision.** One flag, `--json`: scan, write a JSON document to stdout, exit.

**Read-only by construction, not by discipline.** The `--json` path constructs
neither a `tea.Program` nor a `clean.Cleaner`. That is what makes it headless,
and it is also the whole safety argument: the code that deletes is never built,
so no bug in the report path can delete anything. A test stubs the TUI entry
point and asserts `--json` never reaches it, so the guarantee is checked rather
than described.

`--json` with `--permanent` exits 2 with an explanation. Silently ignoring a
flag that reads as destructive is worse than refusing: the caller believes one
of the two flags is doing something it is not.

**stdout is the document and nothing else.** No progress heartbeat — scanning
`/` is slow, but anything else on stdout would corrupt the document. stderr
stays empty on success, which keeps the contract simply "stdout is JSON".
Errors go to stderr.

Rejected: a `--yes`-style non-interactive delete. The safety model leans on the
confirmation screen; a headless delete is a separate and much riskier feature.

## Ordering and units are borrowed, not re-derived

Row order comes from `findings.GroupAndSort` and sizes from
`findings.HumanSize`, so the JSON agrees with what the TUI shows: Safe, then
Review, then Info, largest first inside each group. Same data, same order,
different renderer. Re-deriving either would let the two interfaces disagree
about the same scan.

`totals` covers every row in the document, Info included, because it describes
the document. Reclaimable space is `by_safety`, which is what separates
regenerable caches from the user's own data — on the mini, 12.2 GB Safe and
19.7 GB Review against 40.6 GB of Info that must never be suggested.

## Where the code went

- **New `internal/report`** — the DTOs, their JSON tags, `Build` and `Encode`.
  Kept out of `findings` so the wire format can evolve without touching the
  model shared by scanner, TUI and cleaner.
- **`cmd/mini-cleanup`** — `main` is now a thin wrapper over
  `run(args, stdout, stderr) int`. Returning a code instead of calling
  `os.Exit`, and taking writers instead of using the globals, is what makes the
  flag wiring testable with no terminal. The two mode runners live in
  `modes.go` so the entry point stays parse-and-dispatch; `main.go` came out at
  109 lines, slightly under where it started.

### Field decisions

- `rule_id` is `""` for unrecognized items and the key is always present;
  `age` is `""` for unknown or recently-touched items. Both empties are
  meaningful, so they are emitted rather than omitted.
- `last_modified` is omitted when `LastMod.IsZero()`, so an unknown mtime never
  encodes as year 0001. A test greps the output for `0001` to keep it that way.
- `protected` is preserved: it marks the rows the cleaner refuses, and a report
  that dropped it would read as if user data were fair game.
- `findings` and `by_safety` encode as `[]`, never `null`, so consumers can
  iterate an empty report without a nil check.

## Testing

- `Build` orders rows Safe → Review → Info and size-desc within a group.
- Totals and per-safety subtotals sum to each other; empty groups are omitted,
  consistent with `GroupAndSort`.
- An empty finding set still produces a valid document with zeroed totals.
- Zero `LastMod` omits the key; `protected: true` survives the round trip;
  `Encode` output decodes back into an identical struct with
  `DisallowUnknownFields`, which also catches a tag drifting from a field.
- Flag wiring: `--json --permanent` and a bad `--min-size` exit non-zero with
  stderr set and stdout empty; `--json` produces one document and never reaches
  the TUI; the default path still does reach it, so the TUI wiring is guarded.

Verified for real, not just under `go test`: an arm64 binary on the mini, with
no controlling terminal, `ssh mini 'mini-cleanup --json --path ~ --min-size
500M' | jq '.totals'` exits 0 through both ends of the pipe with empty stderr,
in 4.5s over 58 findings. Classifications matched what the machine was known to
hold — `~/flocksight` as Info and never suggested, CoreSimulator devices and
Xcode archives as Review, DerivedData and the Tuist `.build` dirs as Safe.

## Three defects found reviewing the first cut

All three were caught by exercising the binary rather than the tests, and all
three are fixed here.

**`--help` exited 2.** Moving from `flag.CommandLine` to a `FlagSet` with
`ContinueOnError` — needed to make `run` testable — silently changed this:
flag's own `ExitOnError` exits 0 for `ErrHelp` and 2 for everything else, and
returning one code for both lost that. `--help` is a successful request for
usage and scripts rely on it. Verified against a binary built from the parent
commit, which exits 0.

**A `--path` that did not exist reported success.** The scan walked nothing and
the tool printed a valid, empty document with exit 0, so a typo was
indistinguishable from a clean disk. A person reading the TUI sees an empty
screen; a script sees `"count": 0` and believes it. `--json` now stats the root
first and fails with exit 1.

**Unreadable directories silently shortened every total.** This was the worst
of the three and was a schema decision, not a slip: `scan.Result.Unreadable`
was collected and deliberately left out of the document. On a tree holding
220 MB with one `chmod 000` directory, the report read `21.0 MB` with nothing
to indicate it was incomplete. Scanning system paths without privileges is
exactly when this bites, and it is exactly the headless audit this feature
exists for. The document now carries `unreadable`, always present so that a
missing key is never ambiguous between "none" and "older tool", with sizes
documented as a lower bound while it is non-zero.

The lesson worth keeping: a number that is quietly wrong is worse than a
missing one, and a machine-readable interface has no reader to notice.

## Not done

- Cleaning from `--json` (see above).
- `TotalFiles` is collected but not in the document; unlike `Unreadable` it
  does not change how the reported sizes should be read.
- Two rule-coverage gaps the report made visible on the mini, both out of scope
  here because this feature changes no rules: `~/cache/edot/esuite/ework-ios`
  (3.7 GB) and `~/builds/.../ework-ios/build` (3.2 GB) land in Info as
  unrecognized, though a GitLab CI cache and an Xcode build directory are
  exactly the shapes a rule should claim. Their siblings under `Tuist/.build`
  do match `spm-build-dirs`.
