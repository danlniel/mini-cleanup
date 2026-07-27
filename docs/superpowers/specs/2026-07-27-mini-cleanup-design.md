# mini-cleanup — Design Spec

**Date:** 2026-07-27
**Status:** Approved for implementation planning
**Repo:** `~/Documents/Personal/mini-cleanup` (public GitHub repo later)

## 1. Product

A macOS smart disk cleaner that runs in the terminal as a TUI (terminal user interface, like `lazygit`/`ncdu`). One command scans the full disk and presents a single findings list of everything cleanable — each item explained: **what it is, whether it's worth cleaning, and what deleting costs you**. Anything big that the tool does *not* recognize is also surfaced (info-only) so nothing eating the disk stays invisible. Removal is safe by default (macOS Trash). Ships as a single self-contained binary — end users never install Go or any runtime.

**Positioning:** existing tools are either explorers that show *where* space went but not *what* things are (ncdu, gdu, dua, DaisyDisk), app uninstallers (Pearcleaner, AppCleaner), opaque paid cleaners (CleanMyMac), or single-ecosystem one-liners (npkill, kondo). mini-cleanup's slot: one clean tool, full-disk aware, explains every item, dev-cache smart, trustworthy removal.

**Success criteria:**
- Reproduces a manual dev-cache cleanup session (DerivedData, Gradle, simulators, node_modules, …) automatically: full home scan completes in well under a minute on Apple Silicon and identifies the same reclaimable space.
- Every listed finding answers three questions in the UI: what is this / is it safe / what does deleting cost.
- Compiled binary runs standalone on a Mac with zero dependencies.

## 2. Decisions log (from brainstorm)

| Decision | Choice |
|---|---|
| Form factor | TUI app (keyboard-driven, single binary) |
| Stack | Go + Bubble Tea (charmbracelet) + lipgloss |
| Scope | Full-disk scan; smart findings list; **no** folder-tree browsing mode |
| Unknowns | Big unrecognized items surfaced info-only (≥ threshold, default 1 GB) |
| System noise | macOS system paths ignored unless big → then shown info-only |
| Removal | Trash by default; `--permanent` opt-in flag |
| Distribution | Prebuilt darwin binaries via GitHub Releases (goreleaser); no runtime deps |
| v1 platform | macOS only (Linux = roadmap) |

## 3. Architecture

```
cmd/mini-cleanup/     entry point, flag parsing
internal/scan/        parallel filesystem walker (goroutine worker pool)
internal/rules/       rule definitions + matching engine
internal/findings/    finding model, grouping, sorting, totals
internal/clean/       removal engine (Trash / permanent), denylist, post-clean report
internal/tui/         Bubble Tea UI (scanning → findings → confirm → done)
```

One-way data flow: `scan` walks the filesystem → `rules` classifies paths during the walk → `findings` aggregates matches into displayable findings → `tui` renders and collects selection → `clean` executes → result report. Each package has one purpose and is independently unit-testable; the TUI is a thin layer over `findings`.

### Finding model

```go
type Finding struct {
    RuleID   string    // "" for unrecognized items
    Category string    // "Xcode", "Android / Gradle", "JavaScript", "Unrecognized", ...
    Path     string    // absolute path (one finding per matched root)
    Size     int64     // recursive bytes
    Items    int       // recursive file count
    LastMod  time.Time // max mtime seen in subtree → "untouched for 8 months"
    Safety   Safety    // Safe | Review | Info
}
```

Multi-instance rules (e.g. `**/node_modules`) produce one finding per matched directory, groupable in the UI under one header with a combined subtotal.

## 4. Rules engine

Rules are **data, not code** — adding a detector is a small, reviewable contribution.

```go
type Rule struct {
    ID       string   // "xcode-deriveddata"
    Category string   // "Xcode"
    Match    string   // absolute path, ~-prefixed path, or glob ("**/node_modules")
    Guard    []string // sibling files required in the matched dir's parent, e.g. ["package.json"]
    Safety   Safety   // Safe | Review
    What     string   // "Xcode build output & indexes"
    Cost     string   // "Next build per project is slower (full rebuild)"
}
```

- `Match` supports: exact home-relative paths and `**/name` suffix globs.
- `Guard` prevents false positives: `**/build` only matches when the parent dir contains `build.gradle`/`build.gradle.kts`; `**/node_modules` requires a sibling `package.json`.
- Matched directories are not descended into for further rule matching (a `node_modules` inside another `node_modules` is part of the outer finding).
- **Precedence:** the most specific match wins — a path claimed by a narrower rule (e.g. `~/Library/Caches/Homebrew`) is excluded from any broader rule that also covers it (e.g. the `app-caches` aggregate over `~/Library/Caches`). **Precedence binds removal too:** removing an aggregate finding deletes its contents entry-by-entry, keeps the directory itself, and skips any child path claimed by another rule — an aggregate's removal must never touch what its Size excludes.

### Safety levels

| Level | Meaning | UI behavior |
|---|---|---|
| ♻ **Safe** | Regenerates automatically on next build/install | Bulk-selectable (`a` = select all Safe) |
| ⚠ **Review** | Deletable but has a real cost (resets, re-downloads, irreversibility) | Opt-in per item only |
| ○ **Info** | Big unrecognized or system item ≥ threshold | Never suggested; deletable only via explicit per-item confirm; blocked entirely under protected roots |

### Seed rules (v1)

| ID | Match | Guard | Safety | Cost summary |
|---|---|---|---|---|
| xcode-deriveddata | `~/Library/Developer/Xcode/DerivedData` | — | Safe | next build slower |
| xcode-devicesupport | `~/Library/Developer/Xcode/iOS DeviceSupport` (+ watchOS/tvOS) | — | Safe | recreated on device connect |
| xcode-caches | `~/Library/Caches/com.apple.dt.Xcode` | — | Safe | — |
| xcode-archives | `~/Library/Developer/Xcode/Archives` | — | Review | dSYMs/re-distribution lost |
| simulator-devices | `~/Library/Developer/CoreSimulator/Devices` | — | Review | simulators reset; apps reinstall |
| simulator-caches | `~/Library/Developer/CoreSimulator/Caches` | — | Safe | — |
| gradle-caches | `~/.gradle/caches`, `~/.gradle/daemon`, `~/.gradle/wrapper` | — | Safe | deps re-download (never touches `gradle.properties`) |
| android-avd | `~/.android/avd` | — | Review | emulators reset |
| gradle-build-dirs | `**/build` | `build.gradle`, `build.gradle.kts` | Safe | rebuild needed |
| node-modules | `**/node_modules` | `package.json` | Safe | `npm/yarn/pnpm install` restores |
| npm-cache | `~/.npm` | — | Safe | re-download |
| yarn-cache | `~/Library/Caches/Yarn` | — | Safe | re-download |
| pnpm-store | `~/Library/pnpm/store` | — | Safe | re-download |
| pods-dirs | `**/Pods` | `Podfile` | Safe | `pod install` restores |
| cocoapods-cache | `~/Library/Caches/CocoaPods` | — | Safe | re-download |
| spm-build-dirs | `**/.build` | `Package.swift` | Safe | SPM re-resolves (covers `Tuist/.build`) |
| cargo-registry | `~/.cargo/registry` | — | Safe | crates re-download |
| cargo-target-dirs | `**/target` | `Cargo.toml` | Safe | rebuild needed |
| go-mod-cache | `~/go/pkg/mod` | — | Safe | modules re-download |
| pip-cache | `~/Library/Caches/pip` | — | Safe | re-download |
| venv-dirs | `**/.venv` | `pyproject.toml`, `requirements.txt` | Review | recreate env manually |
| docker-vm | `~/Library/Containers/com.docker.docker/Data/vms` | — | Review | ALL images/containers/volumes lost |
| colima | `~/.colima` | — | Review | VM + images lost |
| homebrew-cache | `~/Library/Caches/Homebrew` | — | Safe | re-download |
| app-caches | `~/Library/Caches` (aggregate, minus dev entries above) | — | Review | apps rebuild caches; some re-download data |
| logs | `~/Library/Logs`, `/Library/Logs` | — | Safe | diagnostic history lost |
| trash | `~/.Trash` | — | Review | emptying is irreversible (this finding is always a permanent empty — "move to Trash" does not apply to the Trash itself; **the confirm screen must repeat this warning whenever the trash finding is selected**) |
| ios-backups | `~/Library/Application Support/MobileSync/Backup` | — | Review | device backups lost |

Roadmap rules (not v1): Unity `Library/`, JetBrains caches, Flutter/Dart pub cache, Composer, Maven `~/.m2`.

## 5. Scanning

- Default root: `/`. `--path <dir>` scopes the scan.
- **Two exclusion tiers:**
  - *Sized-only* (`/System`, `/private/var/vm`): walked for size accounting only — no rule matching, no unrecognized-detection recursion. If total ≥ threshold, shown as a single ○ Info entry.
  - *Fully skipped* (`/Volumes` external/network mounts, **firmlink duplicates `/System/Volumes/Data` and `/System/Volumes/VM`** — walking them double-counts the entire data volume/swap, Time Machine local snapshots, dataless/cloud-placeholder files — detected via file flags so iCloud content is never downloaded by scanning): not walked at all.
- Parallel walk with a worker pool sized to CPU count; symlinks never followed; hard-link double-counting avoided by inode tracking for multi-linked files.
- Permission-denied dirs are skipped, counted, and reported: *"N locations unreadable — grant Terminal Full Disk Access in System Settings to include them."* The tool never requests elevation itself.
- During the walk, each finding records subtree max-mtime → rendered as an age ("untouched for 8 months") = the "worth cleaning" signal, obtained at zero extra cost.
- Unrecognized detection: after rule matching, any remaining directory whose aggregated size (excluding rule-matched subtrees) ≥ threshold (default 1 GB, `--min-size`) becomes an ○ Info finding. To report the most useful path, the finding descends to the deepest directory that still holds ≥ 80% of that size (a 30 GB `~/Movies/raw-footage` reports that folder, not `~/Movies`); siblings that independently exceed the threshold become separate findings. **A candidate that contains the home directory or any protected root is never kept as a finding** — resolution always descends into its candidate children instead (and drops the candidate if it has none): the tool must never offer an ancestor of protected data for deletion.

## 6. UI

Four screens, keyboard-driven, Bubble Tea + lipgloss. Style: calm and minimal — restrained palette (green ♻ / yellow ⚠ / dim ○), size bars, generous whitespace, no noise.

1. **Scanning** — spinner, live counters (files seen, GB mapped), currently walked path, elapsed time.
2. **Findings** — grouped list (♻ Safe → ⚠ Review → ○ Info), each group sorted by size desc. Row: selection checkbox, name, size bar, size, age. Footer: total scanned / total reclaimable / **selected total**. Keys: `↑↓`/`jk` move, `space` toggle, `a` select-all-Safe, `enter` detail pane (full path, what-is-this, cost, item count, age), `/` filter, `c` proceed to confirm, `q` quit, `?` help overlay.
3. **Confirm** — exact list of paths to be removed, destination (Trash vs permanent — permanent shows an extra warning line), selected total; `y` executes, `esc` back.
4. **Done** — freed total, per-item results, failures (if any) with reasons, note that items sit in Trash until emptied.

## 7. Safety model

- **Trash by default:** items are renamed into `~/.Trash` with collision-safe names (`name`, `name 2`, …). Items on another volume are renamed into that volume's `.Trashes/<uid>/` (still a same-volume rename — never a copy). Everything is restorable until the user empties Trash.
- `--permanent` flag switches to direct removal with an extra confirmation step.
- **Protection is bidirectional:** a path is blocked if it lies *under* a protected root **or if it *contains* one** (or contains/equals the home directory itself) — deleting an ancestor of protected data is deleting the data. The Protected flag is computed for **every** finding (not only Info) so the UI never offers a never-deletable item for selection.
- **Protected roots (hard-coded, rules can never override; Info items under them are shown but marked "protected — delete manually"):** `~/Documents`, `~/Desktop`, `~/Pictures`, `~/Movies`, `~/Music`, `/Applications`, `/System`, `/usr`, `/bin`, `/sbin`, `/etc`, `/opt`. `~/Library` is protected *except* paths matched by an explicit rule. `~/Downloads` is deliberately **not** protected (classic junk staging area) — Info items there are deletable after per-item confirm.
- Every deletion re-verifies immediately before removal that the path still exists, is still a directory/file of the expected kind, and still matches its rule (guards included).
- Nothing is ever removed without the confirm screen. No auto/background mode exists in v1.

## 8. CLI surface (v1 — deliberately tiny)

```
mini-cleanup                 # scan full disk → TUI
mini-cleanup --path ~/dev    # scoped scan
mini-cleanup --min-size 500M # unrecognized-item threshold (default 1G)
mini-cleanup --permanent     # delete instead of moving to Trash
mini-cleanup --version
```

No config file, no daemon, no scheduling, no JSON output in v1 (README roadmap only).

## 9. Testing

TDD throughout.

- **rules:** table-driven tests; synthetic fixture trees in `t.TempDir()` (fake DerivedData, `node_modules` with and without `package.json` guard, nested `node_modules`, `build` dir with/without Gradle files).
- **scan:** fixture-tree walking — sizes, age aggregation, symlink non-following, permission-denied handling, exclusion list.
- **findings:** grouping, sorting, subtotal math, threshold logic.
- **clean:** Trash-move correctness (collision naming), denylist enforcement (attempts on protected roots must fail), re-verification before removal, permanent mode.
- **tui:** Bubble Tea model `Update` functions are pure — unit-test key handling, selection state, and screen transitions without a terminal.
- CI: GitHub Actions — `go test ./...` + `go vet` + lint on macos-latest; goreleaser builds darwin-arm64/amd64 on tags.

## 10. Repo & distribution

- MIT license; README with demo GIF, install instructions (Releases download now; `brew tap` later), and a "safety model" section up front (trust is the product).
- `CONTRIBUTING.md` centered on "how to add a rule" (the intended contribution path).
- goreleaser config producing standalone darwin binaries — end users never need Go.
- Git repo initialized from first commit; Daniel pushes to his public GitHub when ready.

## 11. Non-goals (v1) / roadmap

- Linux support (rules are path-data; mostly new rule sets) — roadmap.
- Folder-tree explorer view — roadmap, maybe.
- App uninstaller features (Pearcleaner et al. own that) — non-goal.
- Config file, scheduling, JSON output, localization — roadmap.
