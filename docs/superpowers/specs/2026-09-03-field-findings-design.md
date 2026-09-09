# Design: field findings from a 109 GB cleanup

Status: implemented
Date: 2026-09-03

## Where this came from

A real cleanup on the author's Mac took the data volume from 14 GB free (97%
full) to 123 GB free (71%). Every change below is something that run exposed.
Nothing here is speculative; each rule was matched against a real directory
with real bytes before being written down.

## Problem 1 — a read-only tree defeats permanent removal

`os.RemoveAll` stopped partway through the Go module cache with `EACCES`:

```
rm: .../packages/pkg/mod/go.opencensus.io@v0.22.0/go.mod: Permission denied
```

Go writes its module cache read-only on purpose. Files land as 0444 and
directories as 0555. Unlinking a child needs write and execute on its parent,
so removal fails after clearing whatever happened to be writable.

This is not an edge case. It is exactly what the shipped `go-mod-cache` rule
points at, which means that rule could not be cleaned in `--permanent` mode.
Trash mode was never affected: it renames the top directory, which only needs
write permission on the grandparent.

**Decision.** `removeAllForce` retries once after adding owner `rwx` to the
directories inside the target. Files are left alone, because removing a
read-only file only needs permission on the directory holding it. The walk
does not follow symlinks, and the path has already cleared `Blocked` and
`Reverify`, so widening permissions stays inside a tree about to be deleted.
On failure the original removal error is reported, not the chmod error.

Rejected: chmod everything up front on every removal. It does unnecessary work
on the common path and loosens permissions on trees that would have deleted
cleanly.

## Problem 2 — the two largest finds matched no rule

Roughly 50 GB of what was cleared was invisible to the tool, including the
single biggest item after device symbols:

| Location | Found | Rule before |
|---|---|---|
| `~/.asdf/installs/golang/*/packages` | 18.5 GB | none |
| `~/.cache/uv` | 13 GB | none |
| `~/Library/Caches/Google/AndroidStudio*` | 9.2 GB | none |
| `~/Library/Caches/go-build` | 5.4 GB | none |
| `~/.Genymobile/Genymotion` | 3.9 GB | none |
| `~/Library/Caches/*.ShipIt` | 3.4 GB | none |
| `~/Library/Developer/Xcode/UserData/Previews` | 2.8 GB | none |
| `**/.next`, `**/.jest-cache` | 2.1 GB | none |

The asdf entry deserves its own note. asdf and mise point `GOPATH` *inside*
each installed toolchain, so a machine that has moved from asdf to mise keeps
a full module cache per abandoned Go version. Two dead toolchains held 16.7 GB.

**Decision.** Nineteen new rules across Go, Python, JavaScript, Java,
Dart/Flutter, PHP, Xcode, Android and macOS. Seed goes from 28 to 47.

Several needed a path shape the matcher could not express, so `Match` gained a
third form: a wildcard segment (`~/.asdf/installs/golang/*/packages`) expanded
with `filepath.Glob` when the matcher is built. A wildcard matching nothing is
inert rather than a match-everything, and only directories are kept.

Rejected: a `**/packages` glob with guards. Too broad, and guards on a name
that generic invite false positives on user data.

## Problem 3 — versioned caches are all-or-nothing

`iOS DeviceSupport` was one 32 GB row across nine OS versions. Accepting it
deletes the symbols for the phone in daily use; refusing it keeps 25 GB of
symbols for iOS 13. The row is unanswerable as posed. Xcode Archives, per
version IDE caches and toolchain installs all have this shape.

**Decision.** `PerChild` on a rule emits one finding per immediate
subdirectory. `KeepNewest: N` downgrades the N most recently modified children
to `Review` and says why, so the version still in use is flagged rather than
silently offered. Age already renders on every row, which turns out to be the
whole signal: the stale versions announce themselves.

Applied to `xcode-devicesupport` and `xcode-archives`, both with
`KeepNewest: 1`.

### The floor, and why it exists

The first implementation made this worse before it made it better. Archives on
the test machine holds nine meaningful dates and nineteen that are empty or a
few KB, so per-child turned nine rows into twenty-eight and buried the useful
ones.

Children below `perChildMinSize` (10 MiB) are therefore folded away. They still
count toward scan totals, matching how loose files beside the children are
handled. If *no* child clears the floor the whole match is reported as one
finding, so a directory made of many small children is never silently dropped.
On the real Archives directory this is 11 rows instead of 30.

## Testing

- A fixture builds the 0444/0555 module-cache shape and asserts permanent mode
  clears it. It skips itself if plain `RemoveAll` ever starts coping, so it
  keeps testing the fix rather than the platform.
- A sibling-directory test proves `removeAllForce` neither deletes nor
  re-permissions anything outside its argument.
- Wildcard expansion is tested both ways: resolving to real directories, and
  staying inert when nothing matches.
- Per-child is tested for one row per version, correct `KeepNewest` downgrade,
  loose-file accounting, the size floor, the whole-match fallback, and an
  empty directory producing nothing.
- `TestSeedIntegrity` now also rejects `KeepNewest` without `PerChild`, and any
  `**/` rule with no guards.

## Not done

Deliberately out of scope: `~/Library/Caches/JetBrains` (unverified on the test
machine), and rustup toolchains and nvm versions (version-manager installs,
better handled by their own tooling).

The non-interactive `--json` output mode listed here originally was built on
2026-09-09 — see
[2026-09-09-json-report-mode-design.md](2026-09-09-json-report-mode-design.md).
