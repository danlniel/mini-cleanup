# mini-cleanup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build mini-cleanup v1 — a macOS TUI smart disk cleaner (full-disk scan → explained findings → safe Trash-based removal) shipping as a single standalone Go binary.

**Architecture:** One-way data flow across five small packages: `scan` (parallel walker) consults `rules` (data-driven detectors) and emits `findings` (model + grouping); `tui` (Bubble Tea) renders findings and collects selection; `clean` executes removal with a hard denylist. `cmd/mini-cleanup` wires flags and channels together.

**Tech Stack:** Go 1.22+, charmbracelet/bubbletea + lipgloss (TUI), stdlib elsewhere. Tests: stdlib `testing` with `t.TempDir()` fixtures.

**Spec:** `docs/superpowers/specs/2026-07-27-mini-cleanup-design.md` (authoritative for behavior; read it before starting any task).

## Global Constraints

- Go 1.24+ (bubbletea v1.3 floor; amended from 1.22 during Task 1); module name `mini-cleanup` (updated to the real GitHub path just before first public push).
- External deps allowed: `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/lipgloss` ONLY. Everything else stdlib.
- macOS-only v1; binary must run standalone (no Go toolchain on the user's machine).
- Sizes are 1000-based ("11.0 GB", like Finder). Threshold default 1 GB.
- Safety levels: `Safe` (bulk-selectable), `Review` (opt-in per item), `Info` (never suggested; per-item only; blocked under protected roots).
- Removal default = move to Trash (same-volume rename); `--permanent` opt-in. The `trash` rule's finding is ALWAYS a permanent empty.
- All code identifiers and comments in English. TDD: never write implementation before its failing test. Commit after every task (all commits end with the trailer `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`).
- Working directory for every command: `/Users/danielsunarjo/Documents/Personal/mini-cleanup`.

## File Structure

```
go.mod / go.sum                     module + the two charmbracelet deps
.gitignore, LICENSE                 repo hygiene (Task 1)
cmd/mini-cleanup/main.go            flags, wiring, tea.Program        (Tasks 1, 7)
cmd/mini-cleanup/main_test.go       parseSize tests                   (Task 7)
internal/findings/findings.go       Finding model, grouping, humanize (Task 2)
internal/findings/findings_test.go
internal/rules/rules.go             Rule type + Seed() rule table     (Task 3)
internal/rules/match.go             Matcher (exact/glob/guards)       (Task 3)
internal/rules/rules_test.go
internal/scan/scan.go               parallel walker + Info detection  (Task 4)
internal/scan/scan_test.go
internal/clean/clean.go             Cleaner, Blocked(), trash logic   (Task 5)
internal/clean/clean_test.go
internal/tui/tui.go                 Bubble Tea Model (4 screens)      (Task 6)
internal/tui/tui_test.go
README.md, CONTRIBUTING.md          public-repo docs                  (Task 8)
.github/workflows/ci.yml            test + vet on macos-latest        (Task 8)
.goreleaser.yaml                    darwin arm64/amd64 binaries       (Task 8)
```

---

### Task 1: Scaffold — module, deps, license, buildable stub

**Files:**
- Create: `go.mod` (via `go mod init`), `.gitignore`, `LICENSE`, `cmd/mini-cleanup/main.go`

**Interfaces:**
- Consumes: nothing.
- Produces: buildable module `mini-cleanup`; `var version = "dev"` in package main (later stamped via ldflags).

- [ ] **Step 1: Init module and fetch deps**

```bash
cd /Users/danielsunarjo/Documents/Personal/mini-cleanup
go mod init mini-cleanup
go get github.com/charmbracelet/bubbletea@latest github.com/charmbracelet/lipgloss@latest
```

Expected: `go.mod` created; `go get` resolves without error.

- [ ] **Step 2: Write `.gitignore`**

```gitignore
/mini-cleanup
/dist/
.DS_Store
```

- [ ] **Step 3: Write `LICENSE` (MIT)**

```text
MIT License

Copyright (c) 2026 Daniel Sunarjo

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

- [ ] **Step 4: Write minimal `cmd/mini-cleanup/main.go`**

```go
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is stamped at release time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("mini-cleanup", version)
		os.Exit(0)
	}
	fmt.Println("mini-cleanup: TUI coming in Task 7")
}
```

- [ ] **Step 5: Verify it builds and runs**

```bash
go build ./... && go vet ./... && go run ./cmd/mini-cleanup --version
```

Expected: prints `mini-cleanup dev`, exit 0.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "chore: scaffold Go module, deps, license, cli stub"
```

---

### Task 2: `findings` package — model, grouping, humanize, age

**Files:**
- Create: `internal/findings/findings.go`
- Test: `internal/findings/findings_test.go`

**Interfaces:**
- Consumes: nothing (leaf package).
- Produces (used by every later task):
  - `type Safety int` with constants `Safe`, `Review`, `Info` and `func (s Safety) String() string` → `"Safe"/"Review"/"Info"`.
  - `type Finding struct { RuleID, Category, Path string; Size int64; Items int; LastMod time.Time; Safety Safety; What, Cost string; Protected bool }` (extends the spec model with `What`/`Cost` — copied from the matched rule so the TUI detail pane needs no rules lookup — and `Protected` for the safety gate).
  - `type Group struct { Safety Safety; Findings []Finding; Total int64 }`
  - `func GroupAndSort(fs []Finding) []Group` — order Safe→Review→Info, findings size-desc inside each group, empty groups omitted.
  - `func TotalSize(fs []Finding) int64`
  - `func HumanSize(b int64) string` — 1000-based, one decimal: `"11.0 GB"`, `"532.4 MB"`, `"999 B"`.
  - `func Age(last, now time.Time) string` — `""` if `last.IsZero()` or younger than 30 days; else `"untouched for N days/months/years"` (months = days/30, years = days/365; use years when ≥ 365, months when ≥ 60, else days).

- [ ] **Step 1: Write the failing test**

```go
package findings

import (
	"testing"
	"time"
)

func TestHumanSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{999, "999 B"},
		{1500, "1.5 KB"},
		{532_400_000, "532.4 MB"},
		{11_000_000_000, "11.0 GB"},
		{2_300_000_000_000, "2.3 TB"},
	}
	for _, c := range cases {
		if got := HumanSize(c.in); got != c.want {
			t.Errorf("HumanSize(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		last time.Time
		want string
	}{
		{time.Time{}, ""},
		{now.AddDate(0, 0, -5), ""},
		{now.AddDate(0, 0, -45), "untouched for 45 days"},
		{now.AddDate(0, 0, -240), "untouched for 8 months"},
		{now.AddDate(0, 0, -800), "untouched for 2 years"},
	}
	for _, c := range cases {
		if got := Age(c.last, now); got != c.want {
			t.Errorf("Age(%v) = %q, want %q", c.last, got, c.want)
		}
	}
}

func TestGroupAndSort(t *testing.T) {
	fs := []Finding{
		{Path: "/a", Size: 10, Safety: Review},
		{Path: "/b", Size: 30, Safety: Safe},
		{Path: "/c", Size: 20, Safety: Safe},
	}
	gs := GroupAndSort(fs)
	if len(gs) != 2 {
		t.Fatalf("got %d groups, want 2 (empty Info group omitted)", len(gs))
	}
	if gs[0].Safety != Safe || gs[1].Safety != Review {
		t.Fatalf("group order wrong: %v, %v", gs[0].Safety, gs[1].Safety)
	}
	if gs[0].Findings[0].Path != "/b" || gs[0].Findings[1].Path != "/c" {
		t.Errorf("Safe group not size-desc: %+v", gs[0].Findings)
	}
	if gs[0].Total != 50 {
		t.Errorf("Safe group Total = %d, want 50", gs[0].Total)
	}
	if TotalSize(fs) != 60 {
		t.Errorf("TotalSize = %d, want 60", TotalSize(fs))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/findings/`
Expected: FAIL (compile error: undefined types/functions).

- [ ] **Step 3: Write the implementation**

```go
// Package findings defines the finding model shared by scanner, TUI and cleaner.
package findings

import (
	"fmt"
	"sort"
	"time"
)

// Safety classifies how risky deleting a finding is.
type Safety int

const (
	// Safe regenerates automatically on the next build/install.
	Safe Safety = iota
	// Review is deletable but has a real cost (resets, re-downloads).
	Review
	// Info is big-but-unrecognized; never suggested for cleanup.
	Info
)

func (s Safety) String() string {
	switch s {
	case Safe:
		return "Safe"
	case Review:
		return "Review"
	default:
		return "Info"
	}
}

// Finding is one cleanable (or informational) item discovered by a scan.
type Finding struct {
	RuleID    string // "" for unrecognized items
	Category  string
	Path      string
	Size      int64
	Items     int
	LastMod   time.Time // max mtime seen in subtree
	Safety    Safety
	What      string // human explanation of what this is
	Cost      string // what deleting costs the user
	Protected bool   // under a protected root: shown but not deletable
}

// Group is one safety-level section for display.
type Group struct {
	Safety   Safety
	Findings []Finding
	Total    int64
}

// GroupAndSort buckets findings Safe→Review→Info, size-desc within each
// group. Empty groups are omitted.
func GroupAndSort(fs []Finding) []Group {
	var gs []Group
	for _, s := range []Safety{Safe, Review, Info} {
		g := Group{Safety: s}
		for _, f := range fs {
			if f.Safety == s {
				g.Findings = append(g.Findings, f)
				g.Total += f.Size
			}
		}
		if len(g.Findings) > 0 {
			sort.Slice(g.Findings, func(i, j int) bool {
				return g.Findings[i].Size > g.Findings[j].Size
			})
			gs = append(gs, g)
		}
	}
	return gs
}

// TotalSize sums the sizes of all findings.
func TotalSize(fs []Finding) int64 {
	var t int64
	for _, f := range fs {
		t += f.Size
	}
	return t
}

// HumanSize renders bytes 1000-based with one decimal, matching Finder.
func HumanSize(b int64) string {
	const unit = 1000
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGT"[exp])
}

// Age renders how long a finding has been untouched. Empty for unknown or
// recently used (< 30 days) items.
func Age(last, now time.Time) string {
	if last.IsZero() {
		return ""
	}
	days := int(now.Sub(last).Hours() / 24)
	switch {
	case days < 30:
		return ""
	case days >= 365:
		return fmt.Sprintf("untouched for %d years", days/365)
	case days >= 60:
		return fmt.Sprintf("untouched for %d months", days/30)
	default:
		return fmt.Sprintf("untouched for %d days", days)
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/findings/ -v`
Expected: PASS (all three tests).

- [ ] **Step 5: Commit**

```bash
git add internal/findings && git commit -m "feat(findings): finding model, grouping, humanize, age"
```

---

### Task 3: `rules` package — Rule type, Seed() table, Matcher

**Files:**
- Create: `internal/rules/rules.go` (type + seed table), `internal/rules/match.go` (Matcher)
- Test: `internal/rules/rules_test.go`

**Interfaces:**
- Consumes: `findings.Safety`, `findings.Finding` from Task 2.
- Produces (used by scan/clean/cmd):
  - `type Rule struct { ID, Category string; Match []string; Guards []string; Safety findings.Safety; What, Cost string }` — `Match` entries are `~/`-prefixed exact paths OR `**/name` suffix globs. `Guards` = any-of file/dir names that must exist in the matched dir's PARENT (glob rules only).
  - `func Seed() []Rule` — the 28 rules from spec §4, verbatim paths.
  - `func NewMatcher(rs []Rule, home string) *Matcher`
  - `func (m *Matcher) MatchDir(path string, parentEntries []string, insideMatch bool) *Rule` — returns matching rule or nil. When `insideMatch` is true (we're inside an already-matched subtree) only EXACT-path rules can match (spec: nested `node_modules` belongs to the outer finding; exact rules carve out of aggregates).
  - `func (m *Matcher) HasDescendantRule(path string) bool` — true if some exact rule path lies strictly under `path` (walker keeps descending to carve it out).
  - `func (m *Matcher) StillMatches(f findings.Finding) bool` — re-verification before deletion: path still exists, is a directory, and (glob rules) guards still present. Findings with `RuleID == ""` return true if the path merely still exists.

- [ ] **Step 1: Write the failing test**

```go
package rules

import (
	"os"
	"path/filepath"
	"testing"

	"mini-cleanup/internal/findings"
)

func testMatcher(home string) *Matcher { return NewMatcher(Seed(), home) }

func TestExactMatch(t *testing.T) {
	m := testMatcher("/Users/u")
	r := m.MatchDir("/Users/u/Library/Developer/Xcode/DerivedData", nil, false)
	if r == nil || r.ID != "xcode-deriveddata" {
		t.Fatalf("got %+v, want xcode-deriveddata", r)
	}
	// Exact rules still match inside a matched subtree (carve-out).
	if r2 := m.MatchDir("/Users/u/Library/Caches/Homebrew", nil, true); r2 == nil || r2.ID != "homebrew-cache" {
		t.Fatalf("carve-out failed: %+v", r2)
	}
}

func TestGlobMatchWithGuard(t *testing.T) {
	m := testMatcher("/Users/u")
	if r := m.MatchDir("/x/app/node_modules", []string{"package.json", "src"}, false); r == nil || r.ID != "node-modules" {
		t.Fatalf("guarded glob should match, got %+v", r)
	}
	if r := m.MatchDir("/x/photos/node_modules", []string{"IMG_1.jpg"}, false); r != nil {
		t.Fatalf("glob without guard must NOT match, got %+v", r)
	}
	// Glob rules never match inside an already-matched subtree.
	if r := m.MatchDir("/x/app/node_modules/dep/node_modules", []string{"package.json"}, true); r != nil {
		t.Fatalf("nested glob must not match, got %+v", r)
	}
}

func TestHasDescendantRule(t *testing.T) {
	m := testMatcher("/Users/u")
	if !m.HasDescendantRule("/Users/u/Library/Caches") {
		t.Error("Library/Caches has rule children (Homebrew, pip, ...)")
	}
	if m.HasDescendantRule("/Users/u/Library/Caches/Homebrew") {
		t.Error("Homebrew cache has no rule children")
	}
}

func TestStillMatches(t *testing.T) {
	home := t.TempDir()
	m := testMatcher(home)
	proj := filepath.Join(t.TempDir(), "app")
	nm := filepath.Join(proj, "node_modules")
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	f := findings.Finding{RuleID: "node-modules", Path: nm}
	if m.StillMatches(f) {
		t.Error("guard file missing -> must NOT still match")
	}
	if err := os.WriteFile(filepath.Join(proj, "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !m.StillMatches(f) {
		t.Error("guard present -> must still match")
	}
	if !m.StillMatches(findings.Finding{RuleID: "", Path: proj}) {
		t.Error("unrecognized finding: existing path must pass")
	}
	if m.StillMatches(findings.Finding{RuleID: "", Path: filepath.Join(proj, "gone")}) {
		t.Error("missing path must fail")
	}
}

func TestSeedIntegrity(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Seed() {
		if r.ID == "" || r.Category == "" || len(r.Match) == 0 || r.What == "" || r.Cost == "" {
			t.Errorf("rule %q has empty required field", r.ID)
		}
		if seen[r.ID] {
			t.Errorf("duplicate rule ID %q", r.ID)
		}
		seen[r.ID] = true
	}
	if len(Seed()) != 28 {
		t.Errorf("Seed() has %d rules, want 28", len(Seed()))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/rules/`
Expected: FAIL (undefined: Rule, Seed, NewMatcher…).

- [ ] **Step 3: Write `internal/rules/rules.go` (type + seed table)**

The seed table below is the spec §4 table, verbatim. `What`/`Cost` strings are user-facing copy.

```go
// Package rules defines the data-driven detectors mini-cleanup knows about.
package rules

import "mini-cleanup/internal/findings"

// Rule describes one detectable, explainable, cleanable location.
type Rule struct {
	ID       string
	Category string
	// Match entries: "~/"-prefixed exact paths or "**/name" suffix globs.
	Match []string
	// Guards: any-of file names required in the matched dir's parent
	// (glob rules only). Prevents false positives.
	Guards []string
	Safety findings.Safety
	What   string
	Cost   string
}

// Seed returns the built-in v1 rule set (spec §4).
func Seed() []Rule {
	return []Rule{
		{ID: "xcode-deriveddata", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/DerivedData"}, Safety: findings.Safe,
			What: "Xcode build output and indexes", Cost: "Next build per project is slower (full rebuild)"},
		{ID: "xcode-devicesupport", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/iOS DeviceSupport", "~/Library/Developer/Xcode/watchOS DeviceSupport", "~/Library/Developer/Xcode/tvOS DeviceSupport"}, Safety: findings.Safe,
			What: "Debug symbols copied from connected devices", Cost: "Recreated next time each device is connected"},
		{ID: "xcode-caches", Category: "Xcode", Match: []string{"~/Library/Caches/com.apple.dt.Xcode"}, Safety: findings.Safe,
			What: "Xcode download and tooling caches", Cost: "Re-downloaded on demand"},
		{ID: "xcode-archives", Category: "Xcode", Match: []string{"~/Library/Developer/Xcode/Archives"}, Safety: findings.Review,
			What: "App archives from Product > Archive", Cost: "dSYMs and re-distribution of those builds are lost"},
		{ID: "simulator-devices", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Devices"}, Safety: findings.Review,
			What: "iOS/watchOS/tvOS simulator devices and their data", Cost: "Simulators reset; installed apps and their data are gone"},
		{ID: "simulator-caches", Category: "Simulators", Match: []string{"~/Library/Developer/CoreSimulator/Caches"}, Safety: findings.Safe,
			What: "Simulator runtime caches", Cost: "Recreated on next simulator boot"},
		{ID: "gradle-caches", Category: "Android / Gradle", Match: []string{"~/.gradle/caches", "~/.gradle/daemon", "~/.gradle/wrapper"}, Safety: findings.Safe,
			What: "Gradle dependency cache, daemon logs and wrapper distributions", Cost: "Dependencies re-download on next build (gradle.properties is never touched)"},
		{ID: "android-avd", Category: "Android / Gradle", Match: []string{"~/.android/avd"}, Safety: findings.Review,
			What: "Android emulator virtual devices", Cost: "Emulators reset; must be recreated in AVD Manager"},
		{ID: "gradle-build-dirs", Category: "Android / Gradle", Match: []string{"**/build"}, Guards: []string{"build.gradle", "build.gradle.kts"}, Safety: findings.Safe,
			What: "Gradle project build output", Cost: "Next build of that project is a full rebuild"},
		{ID: "node-modules", Category: "JavaScript", Match: []string{"**/node_modules"}, Guards: []string{"package.json"}, Safety: findings.Safe,
			What: "Installed JavaScript dependencies", Cost: "npm/yarn/pnpm install restores them"},
		{ID: "npm-cache", Category: "JavaScript", Match: []string{"~/.npm"}, Safety: findings.Safe,
			What: "npm download cache", Cost: "Packages re-download on next install"},
		{ID: "yarn-cache", Category: "JavaScript", Match: []string{"~/Library/Caches/Yarn"}, Safety: findings.Safe,
			What: "Yarn download cache", Cost: "Packages re-download on next install"},
		{ID: "pnpm-store", Category: "JavaScript", Match: []string{"~/Library/pnpm/store"}, Safety: findings.Safe,
			What: "pnpm content-addressable store", Cost: "Packages re-download on next install"},
		{ID: "pods-dirs", Category: "CocoaPods / SPM", Match: []string{"**/Pods"}, Guards: []string{"Podfile"}, Safety: findings.Safe,
			What: "Installed CocoaPods dependencies", Cost: "pod install restores them"},
		{ID: "cocoapods-cache", Category: "CocoaPods / SPM", Match: []string{"~/Library/Caches/CocoaPods"}, Safety: findings.Safe,
			What: "CocoaPods download cache", Cost: "Pods re-download on next install"},
		{ID: "spm-build-dirs", Category: "CocoaPods / SPM", Match: []string{"**/.build"}, Guards: []string{"Package.swift"}, Safety: findings.Safe,
			What: "Swift Package Manager build directory", Cost: "SPM re-resolves and rebuilds (covers Tuist/.build)"},
		{ID: "cargo-registry", Category: "Rust", Match: []string{"~/.cargo/registry"}, Safety: findings.Safe,
			What: "Cargo crate registry cache", Cost: "Crates re-download on next build"},
		{ID: "cargo-target-dirs", Category: "Rust", Match: []string{"**/target"}, Guards: []string{"Cargo.toml"}, Safety: findings.Safe,
			What: "Rust project build output", Cost: "Next build of that project is a full rebuild"},
		{ID: "go-mod-cache", Category: "Go", Match: []string{"~/go/pkg/mod"}, Safety: findings.Safe,
			What: "Go module cache", Cost: "Modules re-download on next build"},
		{ID: "pip-cache", Category: "Python", Match: []string{"~/Library/Caches/pip"}, Safety: findings.Safe,
			What: "pip download cache", Cost: "Packages re-download on next install"},
		{ID: "venv-dirs", Category: "Python", Match: []string{"**/.venv"}, Guards: []string{"pyproject.toml", "requirements.txt"}, Safety: findings.Review,
			What: "Python virtual environment", Cost: "Recreate manually (python -m venv + reinstall deps)"},
		{ID: "docker-vm", Category: "Docker", Match: []string{"~/Library/Containers/com.docker.docker/Data/vms"}, Safety: findings.Review,
			What: "Docker Desktop VM disk", Cost: "ALL images, containers and volumes are lost; re-pull everything"},
		{ID: "colima", Category: "Docker", Match: []string{"~/.colima"}, Safety: findings.Review,
			What: "Colima VM and images", Cost: "VM and all images are lost; colima start recreates from scratch"},
		{ID: "homebrew-cache", Category: "Homebrew", Match: []string{"~/Library/Caches/Homebrew"}, Safety: findings.Safe,
			What: "Homebrew download cache", Cost: "Formulae re-download on next install/upgrade"},
		{ID: "app-caches", Category: "macOS", Match: []string{"~/Library/Caches"}, Safety: findings.Review,
			What: "Per-app caches (aggregate, minus dev caches listed separately)", Cost: "Apps rebuild caches; some re-download data or sign you out"},
		{ID: "logs", Category: "macOS", Match: []string{"~/Library/Logs", "/Library/Logs"}, Safety: findings.Safe,
			What: "Application and system log files", Cost: "Diagnostic history is lost"},
		{ID: "trash", Category: "macOS", Match: []string{"~/.Trash"}, Safety: findings.Review,
			What: "Files already moved to Trash", Cost: "Emptying is IRREVERSIBLE (this is always a permanent empty)"},
		{ID: "ios-backups", Category: "macOS", Match: []string{"~/Library/Application Support/MobileSync/Backup"}, Safety: findings.Review,
			What: "Local iPhone/iPad backups", Cost: "Device backups are lost; re-backup from the device"},
	}
}
```

- [ ] **Step 4: Write `internal/rules/match.go`**

```go
package rules

import (
	"os"
	"path/filepath"
	"strings"

	"mini-cleanup/internal/findings"
)

type globEntry struct {
	base string // final path component, e.g. "node_modules"
	rule *Rule
}

// Matcher answers "does this directory match a rule?" for the scanner.
type Matcher struct {
	exact map[string]*Rule // expanded absolute path -> rule
	globs []globEntry
	byID  map[string]*Rule
	home  string
}

// NewMatcher expands ~-prefixed rule paths against home and indexes rules.
func NewMatcher(rs []Rule, home string) *Matcher {
	m := &Matcher{exact: map[string]*Rule{}, byID: map[string]*Rule{}, home: home}
	for i := range rs {
		r := &rs[i]
		m.byID[r.ID] = r
		for _, pat := range r.Match {
			if strings.HasPrefix(pat, "**/") {
				m.globs = append(m.globs, globEntry{base: strings.TrimPrefix(pat, "**/"), rule: r})
			} else {
				m.exact[expand(pat, home)] = r
			}
		}
	}
	return m
}

func expand(p, home string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// MatchDir returns the rule matching dir path, or nil. parentEntries are the
// names inside path's parent (for guard checks). insideMatch=true restricts
// matching to exact rules (nested globs join the outer finding; exact rules
// carve out of aggregates like ~/Library/Caches).
func (m *Matcher) MatchDir(path string, parentEntries []string, insideMatch bool) *Rule {
	if r, ok := m.exact[path]; ok {
		return r
	}
	if insideMatch {
		return nil
	}
	base := filepath.Base(path)
	for _, g := range m.globs {
		if g.base != base {
			continue
		}
		if len(g.rule.Guards) == 0 || containsAny(parentEntries, g.rule.Guards) {
			return g.rule
		}
	}
	return nil
}

// HasDescendantRule reports whether an exact rule path lies strictly under
// path — the walker must keep descending to carve those findings out.
func (m *Matcher) HasDescendantRule(path string) bool {
	prefix := path + string(filepath.Separator)
	for p := range m.exact {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// StillMatches re-verifies a finding immediately before deletion (spec §7).
func (m *Matcher) StillMatches(f findings.Finding) bool {
	fi, err := os.Lstat(f.Path)
	if err != nil {
		return false
	}
	if f.RuleID == "" {
		return true // unrecognized: existence is all we can check
	}
	r, ok := m.byID[f.RuleID]
	if !ok || !fi.IsDir() {
		return false
	}
	if len(r.Guards) == 0 {
		return true
	}
	entries, err := os.ReadDir(filepath.Dir(f.Path))
	if err != nil {
		return false
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return containsAny(names, r.Guards)
}

func containsAny(haystack, needles []string) bool {
	for _, h := range haystack {
		for _, n := range needles {
			if h == n {
				return true
			}
		}
	}
	return false
}
```

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/rules/ -v`
Expected: PASS (5 tests).

- [ ] **Step 6: Commit**

```bash
git add internal/rules && git commit -m "feat(rules): rule type, 28 seed rules, matcher with guards and carve-outs"
```

---

### Task 4: `scan` package — parallel walker, exclusion tiers, Info detection

**Files:**
- Create: `internal/scan/scan.go`
- Test: `internal/scan/scan_test.go`

**Interfaces:**
- Consumes: `rules.Matcher` (`MatchDir`, `HasDescendantRule`), `findings.Finding`.
- Produces (used by tui/cmd):
  - `type Options struct { Root, Home string; MinSize int64; Workers int; SizedOnly, Skip []string }`
  - `func DefaultOptions(root, home string) Options` — MinSize 1 GB (1_000_000_000), Workers `runtime.NumCPU()`, SizedOnly `["/System", "/private/var/vm"]`, Skip `["/Volumes", "/dev"]`.
  - `type Progress struct { Files, Bytes int64; Current string }`
  - `type Result struct { Findings []findings.Finding; TotalFiles, TotalBytes int64; Unreadable int }`
  - `func Scan(opts Options, m *rules.Matcher, onProgress func(Progress)) Result` — blocking; caller runs it in a goroutine. `onProgress` may be nil; called at most every 256 files.

**Behavior (spec §5):**
- Symlinks never followed. Permission-denied dirs increment `Unreadable` and are skipped. Dataless/cloud-placeholder files skipped (darwin `Stat_t.Flags & SF_DATALESS`; the check lives behind an injectable `var isDataless func(os.FileInfo) bool` so tests can stub it).
- Rule-matched dir → one Finding with subtree size/items/max-mtime; walk continues inside with `insideMatch=true` so exact rules carve out (their stats do NOT count into the outer finding) and globs don't re-match.
- Unrecognized: unmatched dirs (outside matched subtrees) whose unclaimed size ≥ MinSize become candidates; post-process picks the deepest dir still holding ≥ 80% (spec §5), siblings over threshold become separate findings. Root itself is never a candidate.
- SizedOnly paths: sized sequentially with no rule matching; ≥ MinSize → one Info finding (Category "macOS system"), `Protected` left false here (cmd sets it via `clean.Blocked`).

- [ ] **Step 1: Write the failing test**

```go
package scan

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mini-cleanup/internal/findings"
	"mini-cleanup/internal/rules"
)

// write creates a file of n bytes.
func write(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findByRule(fs []findings.Finding, id string) *findings.Finding {
	for i := range fs {
		if fs[i].RuleID == id {
			return &fs[i]
		}
	}
	return nil
}

func TestScanMatchesRulesAndGuards(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	// guarded node_modules (should match)
	write(t, filepath.Join(root, "app", "package.json"), 10)
	write(t, filepath.Join(root, "app", "node_modules", "dep", "index.js"), 5000)
	// nested node_modules (should merge into outer finding)
	write(t, filepath.Join(root, "app", "node_modules", "dep", "node_modules", "sub", "x.js"), 3000)
	// decoy without guard (should NOT match)
	write(t, filepath.Join(root, "photos", "node_modules", "img.jpg"), 4000)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 2}, m, nil)

	nm := findByRule(res.Findings, "node-modules")
	if nm == nil {
		t.Fatal("guarded node_modules not found")
	}
	if nm.Size != 8000 {
		t.Errorf("nested node_modules must merge: Size = %d, want 8000", nm.Size)
	}
	if nm.Items != 2 {
		t.Errorf("Items = %d, want 2", nm.Items)
	}
	for _, f := range res.Findings {
		if filepath.Base(filepath.Dir(f.Path)) == "photos" {
			t.Errorf("decoy matched: %+v", f)
		}
	}
	if res.TotalBytes != 10+5000+3000+4000 {
		t.Errorf("TotalBytes = %d, want 12010", res.TotalBytes)
	}
}

func TestScanCarveOut(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	// ~/Library/Caches aggregate with Homebrew inside: Homebrew must be its
	// own finding and NOT count into app-caches.
	write(t, filepath.Join(home, "Library", "Caches", "com.some.app", "blob"), 7000)
	write(t, filepath.Join(home, "Library", "Caches", "Homebrew", "pkg.tar"), 9000)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 2}, m, nil)

	brew := findByRule(res.Findings, "homebrew-cache")
	agg := findByRule(res.Findings, "app-caches")
	if brew == nil || agg == nil {
		t.Fatalf("missing findings: brew=%v agg=%v", brew, agg)
	}
	if brew.Size != 9000 {
		t.Errorf("homebrew Size = %d, want 9000", brew.Size)
	}
	if agg.Size != 7000 {
		t.Errorf("app-caches must exclude carved-out Homebrew: Size = %d, want 7000", agg.Size)
	}
}

func TestScanUnrecognizedConcentration(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	// 10000 bytes under movies/raw, movies has only 500 elsewhere:
	// raw holds >80% -> the finding must be movies/raw, not movies.
	write(t, filepath.Join(root, "movies", "raw", "clip.mov"), 10000)
	write(t, filepath.Join(root, "movies", "note.txt"), 500)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 9000, Workers: 1}, m, nil)

	var info []findings.Finding
	for _, f := range res.Findings {
		if f.Safety == findings.Info {
			info = append(info, f)
		}
	}
	if len(info) != 1 {
		t.Fatalf("got %d info findings (%+v), want 1", len(info), info)
	}
	if filepath.Base(info[0].Path) != "raw" {
		t.Errorf("must descend to concentration dir, got %s", info[0].Path)
	}
	if info[0].RuleID != "" || info[0].Category != "Unrecognized" {
		t.Errorf("bad info finding: %+v", info[0])
	}
}

func TestScanSymlinkNotFollowed(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	write(t, filepath.Join(root, "real", "big"), 5000)
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 1}, m, nil)
	if res.TotalBytes != 5000 {
		t.Errorf("symlink was followed: TotalBytes = %d, want 5000", res.TotalBytes)
	}
}

func TestScanHardLinkCountedOnce(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	write(t, filepath.Join(root, "a", "file"), 6000)
	if err := os.Link(filepath.Join(root, "a", "file"), filepath.Join(root, "a", "hardlink")); err != nil {
		t.Skip("hard links unsupported:", err)
	}
	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 1}, m, nil)
	if res.TotalBytes != 6000 {
		t.Errorf("hard link double-counted: TotalBytes = %d, want 6000", res.TotalBytes)
	}
}

func TestScanUnreadableCounted(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	locked := filepath.Join(root, "locked")
	write(t, filepath.Join(locked, "x"), 10)
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 1}, m, nil)
	if res.Unreadable != 1 {
		t.Errorf("Unreadable = %d, want 1", res.Unreadable)
	}
}

func TestScanSizedOnlyAndAge(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	sys := filepath.Join(root, "sys")
	write(t, filepath.Join(sys, "huge"), 20000)
	// age aggregation: max mtime in a matched subtree
	write(t, filepath.Join(root, "app", "package.json"), 10)
	old := filepath.Join(root, "app", "node_modules", "old.js")
	write(t, old, 100)
	past := time.Now().AddDate(0, -8, 0)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 15000, Workers: 1,
		SizedOnly: []string{sys}}, m, nil)

	var sysInfo *findings.Finding
	for i := range res.Findings {
		if res.Findings[i].Category == "macOS system" {
			sysInfo = &res.Findings[i]
		}
	}
	if sysInfo == nil || sysInfo.Size != 20000 {
		t.Fatalf("sized-only info finding wrong: %+v", sysInfo)
	}
	nm := findByRule(res.Findings, "node-modules")
	if nm == nil {
		t.Fatal("node_modules finding missing")
	}
	if nm.LastMod.After(past.Add(time.Hour)) || nm.LastMod.Before(past.Add(-time.Hour)) {
		t.Errorf("LastMod = %v, want ≈ %v", nm.LastMod, past)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/scan/`
Expected: FAIL (undefined: Options, Scan…).

- [ ] **Step 3: Write `internal/scan/scan.go`**

```go
// Package scan walks the filesystem, classifies directories via rules, and
// aggregates findings.
package scan

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"mini-cleanup/internal/findings"
	"mini-cleanup/internal/rules"
)

// Options configures a scan.
type Options struct {
	Root    string
	Home    string
	MinSize int64 // Info threshold in bytes
	Workers int
	// SizedOnly paths are sized for accounting but never rule-matched.
	SizedOnly []string
	// Skip paths are not walked at all.
	Skip []string
}

// DefaultOptions returns spec §5 defaults.
func DefaultOptions(root, home string) Options {
	return Options{
		Root:      root,
		Home:      home,
		MinSize:   1_000_000_000,
		Workers:   runtime.NumCPU(),
		SizedOnly: []string{"/System", "/private/var/vm"},
		Skip:      []string{"/Volumes", "/dev"},
	}
}

// Progress is a live scan progress snapshot.
type Progress struct {
	Files   int64
	Bytes   int64
	Current string
}

// Result is the outcome of a full scan.
type Result struct {
	Findings   []findings.Finding
	TotalFiles int64
	TotalBytes int64
	Unreadable int
}

// isDataless reports whether a file is a cloud placeholder (SF_DATALESS).
// Injectable for tests.
var isDataless = func(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Flags&0x40000000 != 0 // SF_DATALESS
}

type scanner struct {
	opts       Options
	m          *rules.Matcher
	onProgress func(Progress)

	sem chan struct{}

	mu         sync.Mutex
	findings   []findings.Finding
	candidates map[string]stats // unmatched dir -> unclaimed subtree stats

	files      atomic.Int64
	bytes      atomic.Int64
	unreadable atomic.Int64

	hardlinks sync.Map // [2]uint64{dev, ino} -> struct{} for Nlink > 1 files
}

// stats are per-subtree aggregates EXCLUDING subtrees claimed by rules.
type stats struct {
	size  int64
	items int
	last  time.Time
}

func (s *stats) add(c stats) {
	s.size += c.size
	s.items += c.items
	if c.last.After(s.last) {
		s.last = c.last
	}
}

// Scan walks opts.Root. Blocking; run in a goroutine for live progress.
func Scan(opts Options, m *rules.Matcher, onProgress func(Progress)) Result {
	if opts.Workers < 1 {
		opts.Workers = 1
	}
	s := &scanner{
		opts:       opts,
		m:          m,
		onProgress: onProgress,
		sem:        make(chan struct{}, opts.Workers),
		candidates: map[string]stats{},
	}
	skip := map[string]bool{}
	for _, p := range opts.Skip {
		skip[p] = true
	}
	for _, p := range opts.SizedOnly {
		skip[p] = true // excluded from the main walk; sized separately below
	}

	s.walk(opts.Root, false, skip)
	delete(s.candidates, opts.Root)
	s.resolveCandidates()

	for _, p := range opts.SizedOnly {
		if !strings.HasPrefix(p, opts.Root) {
			continue
		}
		st := s.sizeOnly(p)
		if st.size >= opts.MinSize {
			s.findings = append(s.findings, findings.Finding{
				Category: "macOS system", Path: p, Size: st.size, Items: st.items,
				LastMod: st.last, Safety: findings.Info,
				What: "macOS system data (informational)",
				Cost: "System-managed; not deletable from here",
			})
		}
	}

	return Result{
		Findings:   s.findings,
		TotalFiles: s.files.Load(),
		TotalBytes: s.bytes.Load(),
		Unreadable: int(s.unreadable.Load()),
	}
}

// walk returns the subtree stats NOT claimed by any rule finding.
func (s *scanner) walk(dir string, insideMatch bool, skip map[string]bool) stats {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.unreadable.Add(1)
		return stats{}
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}

	var st stats
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if skip[full] || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			r := s.m.MatchDir(full, names, insideMatch)
			process := func() {
				if r != nil {
					cst := s.walk(full, true, skip)
					s.addFinding(findings.Finding{
						RuleID: r.ID, Category: r.Category, Path: full,
						Size: cst.size, Items: cst.items, LastMod: cst.last,
						Safety: r.Safety, What: r.What, Cost: r.Cost,
					})
					return // claimed: contributes nothing upward
				}
				cst := s.walk(full, insideMatch, skip)
				if !insideMatch && cst.size >= s.opts.MinSize {
					s.mu.Lock()
					s.candidates[full] = cst
					s.mu.Unlock()
				}
				mu.Lock()
				st.add(cst)
				mu.Unlock()
			}
			select {
			case s.sem <- struct{}{}:
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-s.sem }()
					process()
				}()
			default:
				process()
			}
			continue
		}
		fi, err := e.Info()
		if err != nil || isDataless(fi) {
			continue
		}
		if s.seenHardlink(fi) {
			continue
		}
		st.add(stats{size: fi.Size(), items: 1, last: fi.ModTime()})
		n := s.files.Add(1)
		s.bytes.Add(fi.Size())
		if s.onProgress != nil && n%256 == 0 {
			s.onProgress(Progress{Files: n, Bytes: s.bytes.Load(), Current: dir})
		}
	}
	wg.Wait()
	return st
}

// sizeOnly walks sequentially for accounting only (SizedOnly tier).
func (s *scanner) sizeOnly(dir string) stats {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.unreadable.Add(1)
		return stats{}
	}
	var st stats
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			st.add(s.sizeOnly(full))
			continue
		}
		fi, err := e.Info()
		if err != nil || isDataless(fi) {
			continue
		}
		if s.seenHardlink(fi) {
			continue
		}
		st.add(stats{size: fi.Size(), items: 1, last: fi.ModTime()})
		s.files.Add(1)
		s.bytes.Add(fi.Size())
	}
	return st
}

// seenHardlink dedupes multi-linked files so they are counted once (spec §5).
func (s *scanner) seenHardlink(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink <= 1 {
		return false
	}
	_, loaded := s.hardlinks.LoadOrStore([2]uint64{uint64(st.Dev), uint64(st.Ino)}, struct{}{})
	return loaded
}

func (s *scanner) addFinding(f findings.Finding) {
	s.mu.Lock()
	s.findings = append(s.findings, f)
	s.mu.Unlock()
}

// resolveCandidates turns the candidate map into Info findings: descend to
// the deepest dir still holding >= 80% of the size (spec §5).
func (s *scanner) resolveCandidates() {
	if len(s.candidates) == 0 {
		return
	}
	paths := make([]string, 0, len(s.candidates))
	for p := range s.candidates {
		paths = append(paths, p)
	}
	sort.Strings(paths) // parents sort before children

	childrenOf := map[string][]string{}
	var roots []string
	for _, p := range paths {
		parent := ""
		for anc := filepath.Dir(p); len(anc) > 1; anc = filepath.Dir(anc) {
			if _, ok := s.candidates[anc]; ok {
				parent = anc
				break
			}
		}
		if parent == "" {
			roots = append(roots, p)
		} else {
			childrenOf[parent] = append(childrenOf[parent], p)
		}
	}

	var keep []string
	var visit func(p string)
	visit = func(p string) {
		kids := childrenOf[p]
		var maxKid int64
		for _, k := range kids {
			if s.candidates[k].size > maxKid {
				maxKid = s.candidates[k].size
			}
		}
		if maxKid*10 >= s.candidates[p].size*8 && len(kids) > 0 { // >= 80%
			for _, k := range kids {
				visit(k)
			}
			return
		}
		keep = append(keep, p)
	}
	for _, r := range roots {
		visit(r)
	}

	for _, p := range keep {
		c := s.candidates[p]
		s.findings = append(s.findings, findings.Finding{
			Category: "Unrecognized", Path: p, Size: c.size, Items: c.items,
			LastMod: c.last, Safety: findings.Info,
			What: "Not recognized by any rule — review before deleting",
			Cost: "Unknown — this is your data",
		})
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/scan/ -v`
Expected: PASS (7 tests). If `TestScanUnreadableCounted` fails when run as root (root reads everything), it may be skipped with `t.Skip` behind an `os.Geteuid() == 0` check — normal dev machines are fine.

- [ ] **Step 5: Race check**

Run: `go test ./internal/scan/ -race`
Expected: PASS, no data races.

- [ ] **Step 6: Commit**

```bash
git add internal/scan && git commit -m "feat(scan): parallel walker with rule matching, carve-outs, info detection"
```

---

### Task 5: `clean` package — Cleaner, Blocked(), Trash semantics

**Files:**
- Create: `internal/clean/clean.go`
- Test: `internal/clean/clean_test.go`

**Interfaces:**
- Consumes: `findings.Finding`.
- Produces (used by tui/cmd):
  - `type Mode int` with `ModeTrash`, `ModePermanent`.
  - `type ItemResult struct { Path string; Freed int64; Err error }`
  - `func Blocked(f findings.Finding, home string) bool` — spec §7 protected roots: `~/Documents`, `~/Desktop`, `~/Pictures`, `~/Movies`, `~/Music`, `/Applications`, `/System`, `/usr`, `/bin`, `/sbin`, `/etc`, `/opt`. `~/Library` is blocked ONLY for findings with `RuleID == ""` (rule-matched Library paths are allowed). `~/Downloads` deliberately NOT protected.
  - `type Cleaner struct { Mode Mode; Home string; TrashDir string; Reverify func(findings.Finding) bool }` — `TrashDir` empty = auto (`~/.Trash`; cross-volume: `<mount>/.Trashes/<uid>`); tests inject a temp dir. `Reverify` nil = existence check only; cmd wires `rules.Matcher.StillMatches`.
  - `func (c *Cleaner) Remove(f findings.Finding) ItemResult`

**Behavior (spec §7):**
- `Remove` order: Blocked? → Reverify? → special-case `trash` rule (ALWAYS permanent empty of contents, `~/.Trash` dir itself kept) → ModeTrash rename / ModePermanent `os.RemoveAll`.
- Trash rename is collision-safe: `name`, `name 2`, `name 3`, …
- Cross-volume: destination is the target's own volume `.Trashes/<uid>/` (same-volume rename, never copy). Volume mount point via `syscall.Statfs` `Mntonname`. If `.Trashes/<uid>` can't be created, return the error (no fallback to permanent!).

- [ ] **Step 1: Write the failing test**

```go
package clean

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mini-cleanup/internal/findings"
)

func mkdirWithFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data"), []byte("xxxx"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBlocked(t *testing.T) {
	home := "/Users/u"
	cases := []struct {
		f    findings.Finding
		want bool
	}{
		{findings.Finding{Path: "/Users/u/Documents/big", RuleID: ""}, true},
		{findings.Finding{Path: "/Applications/Foo.app", RuleID: ""}, true},
		{findings.Finding{Path: "/Users/u/Library/Unknown", RuleID: ""}, true},
		{findings.Finding{Path: "/Users/u/Library/Developer/Xcode/DerivedData", RuleID: "xcode-deriveddata"}, false},
		{findings.Finding{Path: "/Users/u/Downloads/old.dmg", RuleID: ""}, false},
		{findings.Finding{Path: "/Users/u/dev/big-thing", RuleID: ""}, false},
	}
	for _, c := range cases {
		if got := Blocked(c.f, home); got != c.want {
			t.Errorf("Blocked(%q, rule=%q) = %v, want %v", c.f.Path, c.f.RuleID, got, c.want)
		}
	}
}

func TestRemoveToTrashWithCollision(t *testing.T) {
	trash := t.TempDir()
	work := t.TempDir()
	target := filepath.Join(work, "node_modules")
	mkdirWithFile(t, target)
	// pre-existing entry with the same name in trash
	mkdirWithFile(t, filepath.Join(trash, "node_modules"))

	c := &Cleaner{Mode: ModeTrash, Home: work, TrashDir: trash}
	res := c.Remove(findings.Finding{Path: target, Size: 4, RuleID: "node-modules"})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if res.Freed != 4 {
		t.Errorf("Freed = %d, want 4", res.Freed)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Error("target still exists")
	}
	if _, err := os.Stat(filepath.Join(trash, "node_modules 2", "data")); err != nil {
		t.Errorf("collision-renamed trash entry missing: %v", err)
	}
}

func TestRemovePermanent(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "build")
	mkdirWithFile(t, target)
	c := &Cleaner{Mode: ModePermanent, Home: work, TrashDir: t.TempDir()}
	if res := c.Remove(findings.Finding{Path: target, RuleID: "gradle-build-dirs"}); res.Err != nil {
		t.Fatal(res.Err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Error("target still exists after permanent remove")
	}
}

func TestRemoveBlockedAndReverify(t *testing.T) {
	work := t.TempDir()
	c := &Cleaner{Mode: ModeTrash, Home: work, TrashDir: t.TempDir()}

	blocked := findings.Finding{Path: filepath.Join(work, "Documents", "x"), RuleID: ""}
	if res := c.Remove(blocked); res.Err == nil {
		t.Error("blocked path must error")
	}

	target := filepath.Join(work, "proj", "node_modules")
	mkdirWithFile(t, target)
	c.Reverify = func(findings.Finding) bool { return false }
	if res := c.Remove(findings.Finding{Path: target, RuleID: "node-modules"}); res.Err == nil {
		t.Error("failed reverify must error")
	}
	if _, err := os.Stat(target); err != nil {
		t.Error("target must be untouched after failed reverify")
	}
}

func TestRemoveTrashRuleAlwaysEmpties(t *testing.T) {
	work := t.TempDir()
	fakeTrash := filepath.Join(work, ".Trash")
	mkdirWithFile(t, filepath.Join(fakeTrash, "old-item"))
	c := &Cleaner{Mode: ModeTrash, Home: work, TrashDir: t.TempDir()}
	if res := c.Remove(findings.Finding{Path: fakeTrash, RuleID: "trash"}); res.Err != nil {
		t.Fatal(res.Err)
	}
	if _, err := os.Stat(fakeTrash); err != nil {
		t.Error("~/.Trash dir itself must be kept")
	}
	entries, _ := os.ReadDir(fakeTrash)
	if len(entries) != 0 {
		t.Errorf("trash not emptied: %d entries left", len(entries))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/clean/`
Expected: FAIL (undefined: Blocked, Cleaner…).

- [ ] **Step 3: Write `internal/clean/clean.go`**

```go
// Package clean removes findings safely: Trash by default, hard denylist,
// re-verification before every removal.
package clean

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"mini-cleanup/internal/findings"
)

// Mode selects the removal strategy.
type Mode int

const (
	// ModeTrash moves items to the volume's Trash (default, restorable).
	ModeTrash Mode = iota
	// ModePermanent deletes items directly.
	ModePermanent
)

// ItemResult reports the outcome of removing one finding.
type ItemResult struct {
	Path  string
	Freed int64
	Err   error
}

// homeProtected are home-relative roots no finding may ever delete from.
var homeProtected = []string{"Documents", "Desktop", "Pictures", "Movies", "Music"}

// absProtected are absolute roots no finding may ever delete from.
var absProtected = []string{"/Applications", "/System", "/usr", "/bin", "/sbin", "/etc", "/opt"}

// Blocked reports whether removing f is forbidden (spec §7). ~/Library is
// blocked only for unrecognized findings; rule-matched paths there are fine.
func Blocked(f findings.Finding, home string) bool {
	under := func(root string) bool {
		return f.Path == root || strings.HasPrefix(f.Path, root+string(filepath.Separator))
	}
	for _, r := range homeProtected {
		if under(filepath.Join(home, r)) {
			return true
		}
	}
	for _, r := range absProtected {
		if under(r) {
			return true
		}
	}
	if f.RuleID == "" && under(filepath.Join(home, "Library")) {
		return true
	}
	return false
}

// Cleaner removes findings according to Mode.
type Cleaner struct {
	Mode Mode
	Home string
	// TrashDir overrides the trash destination (tests). Empty = automatic:
	// ~/.Trash, or the target volume's /.Trashes/<uid> when cross-volume.
	TrashDir string
	// Reverify re-checks a finding right before removal. nil = existence only.
	Reverify func(findings.Finding) bool
}

// Remove deletes one finding. Order: Blocked → Reverify → trash-rule special
// case → mode-specific removal.
func (c *Cleaner) Remove(f findings.Finding) ItemResult {
	res := ItemResult{Path: f.Path}
	if Blocked(f, c.Home) {
		res.Err = fmt.Errorf("refusing to remove %s: protected location", f.Path)
		return res
	}
	if _, err := os.Lstat(f.Path); err != nil {
		res.Err = fmt.Errorf("re-verification failed: %w", err)
		return res
	}
	if c.Reverify != nil && !c.Reverify(f) {
		res.Err = fmt.Errorf("re-verification failed: %s no longer matches its rule", f.Path)
		return res
	}

	// The Trash finding is always a permanent empty of its CONTENTS.
	if f.RuleID == "trash" {
		entries, err := os.ReadDir(f.Path)
		if err != nil {
			res.Err = err
			return res
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(f.Path, e.Name())); err != nil {
				res.Err = err
				return res
			}
		}
		res.Freed = f.Size
		return res
	}

	if c.Mode == ModePermanent {
		if err := os.RemoveAll(f.Path); err != nil {
			res.Err = err
			return res
		}
		res.Freed = f.Size
		return res
	}

	dest, err := c.trashDest(f.Path)
	if err != nil {
		res.Err = err
		return res
	}
	if err := os.Rename(f.Path, dest); err != nil {
		res.Err = err
		return res
	}
	res.Freed = f.Size
	return res
}

// trashDest returns a collision-safe destination path inside the right trash.
func (c *Cleaner) trashDest(target string) (string, error) {
	dir := c.TrashDir
	if dir == "" {
		var err error
		if dir, err = autoTrashDir(target, c.Home); err != nil {
			return "", err
		}
	}
	base := filepath.Base(target)
	dest := filepath.Join(dir, base)
	for i := 2; ; i++ {
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			return dest, nil
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s %d", base, i))
	}
}

// autoTrashDir picks ~/.Trash for same-volume targets, else the target
// volume's /.Trashes/<uid> (created if needed). Never copies across volumes.
func autoTrashDir(target, home string) (string, error) {
	if dev(target) == dev(home) {
		return filepath.Join(home, ".Trash"), nil
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(target, &st); err != nil {
		return "", err
	}
	mount := mntonname(&st)
	dir := filepath.Join(mount, ".Trashes", fmt.Sprint(os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("cannot create %s (item NOT deleted): %w", dir, err)
	}
	return dir, nil
}

func dev(path string) uint64 {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0
	}
	return uint64(st.Dev)
}

func mntonname(st *syscall.Statfs_t) string {
	b := make([]byte, 0, len(st.Mntonname))
	for _, c := range st.Mntonname {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/clean/ -v`
Expected: PASS (5 tests). (`TestRemoveToTrashWithCollision` uses an injected `TrashDir`, so `t.TempDir()` targets on the same volume exercise the rename path deterministically.)

- [ ] **Step 5: Commit**

```bash
git add internal/clean && git commit -m "feat(clean): trash-first cleaner with denylist, reverify, collision-safe names"
```

---

### Task 6: `tui` package — Bubble Tea model, four screens

**Files:**
- Create: `internal/tui/tui.go`
- Test: `internal/tui/tui_test.go`

**Interfaces:**
- Consumes: `scan.Progress`, `scan.Result`, `findings.*`, `clean.ItemResult`.
- Produces (used by cmd):
  - `type ProgressMsg scan.Progress`, `type ScanDoneMsg scan.Result`, `type CleanDoneMsg []clean.ItemResult`
  - `func New(poll func() tea.Msg, runClean func([]findings.Finding) tea.Cmd, permanent bool) Model` — `poll` blocks until the next scan event and returns `ProgressMsg` or `ScanDoneMsg`; `runClean` returns a `tea.Cmd` that performs removal and yields `CleanDoneMsg`. Both injected so tests use stubs.
  - `Model` implements `tea.Model` (`Init`, `Update`, `View`).

**Behavior (spec §6):** screens scan → findings → confirm → cleaning → done. Keys on findings: `j/k/↑/↓` move (skipping group headers), `space` toggle (only non-Protected rows), `a` select-all-Safe, `enter` detail pane, `/` filter, `c` confirm (needs ≥1 selected), `?` help, `q` quit. Confirm: `y` clean, `esc` back. Key handling switches on `msg.String()` uniformly.

- [ ] **Step 1: Write the failing test**

```go
package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"mini-cleanup/internal/findings"
	"mini-cleanup/internal/scan"
)

func fixtureModel() Model {
	m := New(nil, func(fs []findings.Finding) tea.Cmd {
		return func() tea.Msg { return CleanDoneMsg{{Path: "/x", Freed: 100}} }
	}, false)
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/dd", Size: 300, Safety: findings.Safe, RuleID: "xcode-deriveddata"},
		{Path: "/nm", Size: 200, Safety: findings.Safe, RuleID: "node-modules"},
		{Path: "/sim", Size: 500, Safety: findings.Review, RuleID: "simulator-devices"},
		{Path: "/big", Size: 400, Safety: findings.Info, Protected: true},
	}}
	nm, _ := m.Update(ScanDoneMsg(res))
	return nm.(Model)
}

func key(s string) tea.KeyMsg {
	switch s {
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func press(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	return m
}

func TestScanDoneBuildsFindingsScreen(t *testing.T) {
	m := fixtureModel()
	if m.screen != screenFindings {
		t.Fatalf("screen = %v, want findings", m.screen)
	}
	// 3 groups (Safe, Review, Info) -> 3 headers + 4 finding rows
	if len(m.rows) != 7 {
		t.Fatalf("rows = %d, want 7", len(m.rows))
	}
	if m.rows[m.cursor].header {
		t.Error("cursor must start on a finding row, not a header")
	}
}

func TestNavigationSkipsHeaders(t *testing.T) {
	m := fixtureModel()
	start := m.cursor
	m = press(t, m, "j")
	if m.rows[m.cursor].header || m.cursor == start {
		t.Errorf("j landed wrong: cursor %d (header=%v)", m.cursor, m.rows[m.cursor].header)
	}
	m = press(t, m, "k")
	if m.cursor != start {
		t.Errorf("k must return to %d, got %d", start, m.cursor)
	}
}

func TestSelectionRules(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, " ") // first Safe row (/dd, largest first -> /dd 300? sorted desc: dd 300, nm 200)
	if !m.selected["/dd"] {
		t.Error("space must select the Safe row under cursor")
	}
	// jump to protected Info row: j j j (nm, sim, big)
	m = press(t, m, "j", "j", "j", " ")
	if m.selected["/big"] {
		t.Error("protected Info row must not be selectable")
	}
	m = press(t, m, "a")
	if !m.selected["/dd"] || !m.selected["/nm"] {
		t.Error("a must select all Safe rows")
	}
	if m.selected["/sim"] {
		t.Error("a must not select Review rows")
	}
}

func TestConfirmCleanFlow(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, "c")
	if m.screen != screenFindings {
		t.Fatal("c with empty selection must stay on findings")
	}
	m = press(t, m, " ", "c")
	if m.screen != screenConfirm {
		t.Fatalf("screen = %v, want confirm", m.screen)
	}
	m = press(t, m, "esc")
	if m.screen != screenFindings {
		t.Fatal("esc must go back to findings")
	}
	m = press(t, m, "c")
	nm, cmd := m.Update(key("y"))
	m = nm.(Model)
	if m.screen != screenClean || cmd == nil {
		t.Fatalf("y must enter cleaning with a cmd, screen=%v", m.screen)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if m.screen != screenDone {
		t.Fatalf("CleanDoneMsg must reach done, screen=%v", m.screen)
	}
}

func TestPermanentDoubleConfirm(t *testing.T) {
	m := fixtureModel()
	m.permanent = true
	m = press(t, m, " ", "c", "y")
	if m.screen != screenConfirm || !m.armed {
		t.Fatalf("first y in permanent mode must arm, screen=%v armed=%v", m.screen, m.armed)
	}
	nm, cmd := m.Update(key("y"))
	m = nm.(Model)
	if m.screen != screenClean || cmd == nil {
		t.Fatal("second y must execute")
	}
}

func TestFilter(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, "/", "s", "i", "m", "enter")
	count := 0
	for _, r := range m.rows {
		if !r.header {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("filter 'sim' must leave 1 finding row, got %d", count)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/tui/`
Expected: FAIL (undefined: New, Model…).

- [ ] **Step 3: Write `internal/tui/tui.go`**

```go
// Package tui renders mini-cleanup's four screens with Bubble Tea.
package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"mini-cleanup/internal/clean"
	"mini-cleanup/internal/findings"
	"mini-cleanup/internal/scan"
)

// Messages produced by the wiring in cmd (or by test stubs).
type (
	ProgressMsg  scan.Progress
	ScanDoneMsg  scan.Result
	CleanDoneMsg []clean.ItemResult
)

type screen int

const (
	screenScan screen = iota
	screenFindings
	screenConfirm
	screenClean
	screenDone
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	safeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	reviewStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	infoStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
)

type row struct {
	header bool
	title  string
	f      findings.Finding
}

// Model is the Bubble Tea model for the whole app.
type Model struct {
	screen    screen
	poll      func() tea.Msg
	runClean  func([]findings.Finding) tea.Cmd
	permanent bool

	progress scan.Progress
	result   scan.Result
	groups   []findings.Group

	rows      []row
	cursor    int
	selected  map[string]bool
	filter    string
	filtering bool
	detail    bool
	help      bool
	armed     bool // permanent mode: first y pressed, awaiting second

	results       []clean.ItemResult
	width, height int
}

// New builds the model. poll/runClean are injected by cmd (stubs in tests).
func New(poll func() tea.Msg, runClean func([]findings.Finding) tea.Cmd, permanent bool) Model {
	return Model{poll: poll, runClean: runClean, permanent: permanent, selected: map[string]bool{}}
}

func (m Model) Init() tea.Cmd { return m.pollCmd() }

func (m Model) pollCmd() tea.Cmd {
	if m.poll == nil {
		return nil
	}
	p := m.poll
	return func() tea.Msg { return p() }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case ProgressMsg:
		m.progress = scan.Progress(msg)
		return m, m.pollCmd()
	case ScanDoneMsg:
		m.result = scan.Result(msg)
		m.groups = findings.GroupAndSort(m.result.Findings)
		m.screen = screenFindings
		m.rebuild()
		return m, nil
	case CleanDoneMsg:
		m.results = msg
		m.screen = screenDone
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.screen {
	case screenScan, screenClean:
		if k == "q" {
			return m, tea.Quit
		}
	case screenDone:
		if k == "q" || k == "enter" {
			return m, tea.Quit
		}
	case screenConfirm:
		switch k {
		case "y":
			if m.permanent && !m.armed {
				m.armed = true // extra confirmation step for permanent mode (spec §7)
				return m, nil
			}
			m.screen = screenClean
			return m, m.runClean(m.selectedFindings())
		case "esc", "n":
			m.armed = false
			m.screen = screenFindings
		}
	case screenFindings:
		return m.handleFindingsKey(k, msg)
	}
	return m, nil
}

func (m Model) handleFindingsKey(k string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch k {
		case "esc":
			m.filter, m.filtering = "", false
		case "enter":
			m.filtering = false
		case "backspace":
			if len(m.filter) > 0 {
				m.filter = m.filter[:len(m.filter)-1]
			}
		default:
			if msg.Type == tea.KeyRunes {
				m.filter += string(msg.Runes)
			}
		}
		m.rebuild()
		return m, nil
	}
	if m.detail {
		m.detail = false
		return m, nil
	}
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.help = !m.help
	case "j", "down":
		m.cursor = m.nextRow(m.cursor, +1)
	case "k", "up":
		m.cursor = m.nextRow(m.cursor, -1)
	case " ":
		if len(m.rows) == 0 {
			break
		}
		r := m.rows[m.cursor]
		if !r.header && !r.f.Protected {
			if m.selected[r.f.Path] {
				delete(m.selected, r.f.Path)
			} else {
				m.selected[r.f.Path] = true
			}
		}
	case "a":
		for _, g := range m.groups {
			if g.Safety != findings.Safe {
				continue
			}
			for _, f := range g.Findings {
				if !f.Protected {
					m.selected[f.Path] = true
				}
			}
		}
	case "enter":
		if len(m.rows) > 0 && !m.rows[m.cursor].header {
			m.detail = true
		}
	case "/":
		m.filtering = true
		m.filter = ""
	case "c":
		if len(m.selected) > 0 {
			m.screen = screenConfirm
		}
	}
	return m, nil
}

// rebuild regenerates rows from groups + filter and clamps the cursor.
func (m *Model) rebuild() {
	m.rows = m.rows[:0]
	for _, g := range m.groups {
		var section []row
		for _, f := range g.Findings {
			if m.filter != "" && !strings.Contains(strings.ToLower(f.Path), strings.ToLower(m.filter)) {
				continue
			}
			section = append(section, row{f: f})
		}
		if len(section) == 0 {
			continue
		}
		m.rows = append(m.rows, row{header: true, title: sectionTitle(g)})
		m.rows = append(m.rows, section...)
	}
	m.cursor = m.nextRow(-1, +1)
}

func sectionTitle(g findings.Group) string {
	switch g.Safety {
	case findings.Safe:
		return fmt.Sprintf("SAFE — regenerates automatically (%s)", findings.HumanSize(g.Total))
	case findings.Review:
		return fmt.Sprintf("REVIEW — safe but has a cost (%s)", findings.HumanSize(g.Total))
	default:
		return fmt.Sprintf("LARGE / UNRECOGNIZED — informational (%s)", findings.HumanSize(g.Total))
	}
}

// nextRow returns the nearest non-header row from i in direction d.
func (m Model) nextRow(i, d int) int {
	for j := i + d; j >= 0 && j < len(m.rows); j += d {
		if !m.rows[j].header {
			return j
		}
	}
	if i >= 0 && i < len(m.rows) {
		return i
	}
	return 0
}

func (m Model) selectedFindings() []findings.Finding {
	var out []findings.Finding
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if m.selected[f.Path] {
				out = append(out, f)
			}
		}
	}
	return out
}

func (m Model) selectedTotal() int64 {
	var t int64
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if m.selected[f.Path] {
				t += f.Size
			}
		}
	}
	return t
}

func (m Model) View() string {
	switch m.screen {
	case screenScan:
		return boxStyle.Render(fmt.Sprintf(
			"%s\n\nfiles seen  %d\nmapped      %s\n\n%s",
			titleStyle.Render("mini-cleanup — scanning…"),
			m.progress.Files, findings.HumanSize(m.progress.Bytes),
			dimStyle.Render(truncate(m.progress.Current, 60)),
		))
	case screenFindings:
		return m.viewFindings()
	case screenConfirm:
		return m.viewConfirm()
	case screenClean:
		return boxStyle.Render("cleaning…")
	case screenDone:
		return m.viewDone()
	}
	return ""
}

func (m Model) viewFindings() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("mini-cleanup") + "\n\n")
	if m.detail {
		return m.viewDetail()
	}
	if m.help {
		return boxStyle.Render(
			"j/k move · space select · a all safe · enter details\n" +
				"/ filter · c clean selected · ? close help · q quit")
	}
	now := time.Now()
	var maxSize int64
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if f.Size > maxSize {
				maxSize = f.Size
			}
		}
	}
	for i, r := range m.rows {
		if r.header {
			b.WriteString("\n" + titleStyle.Render(r.title) + "\n")
			continue
		}
		mark := "[ ]"
		if m.selected[r.f.Path] {
			mark = "[x]"
		}
		if r.f.Protected {
			mark = " ✕ "
		}
		style := safeStyle
		switch r.f.Safety {
		case findings.Review:
			style = reviewStyle
		case findings.Info:
			style = infoStyle
		}
		line := fmt.Sprintf("%s %-46s %s %10s  %s",
			mark, truncate(displayPath(r.f.Path), 46), sizeBar(r.f.Size, maxSize),
			findings.HumanSize(r.f.Size), dimStyle.Render(findings.Age(r.f.LastMod, now)))
		if i == m.cursor {
			line = cursorStyle.Render(line)
		} else {
			line = style.Render(line)
		}
		b.WriteString(line + "\n")
	}
	filterNote := ""
	if m.filter != "" || m.filtering {
		filterNote = fmt.Sprintf(" · filter: %q", m.filter)
	}
	unreadable := ""
	if m.result.Unreadable > 0 {
		unreadable = dimStyle.Render(fmt.Sprintf(
			"\n%d locations unreadable — grant Terminal Full Disk Access to include them", m.result.Unreadable))
	}
	var reclaimable int64
	for _, g := range m.groups {
		if g.Safety != findings.Info {
			reclaimable += g.Total
		}
	}
	b.WriteString(fmt.Sprintf("\nscanned %s · reclaimable %s · %s selected%s%s\n%s",
		findings.HumanSize(m.result.TotalBytes), findings.HumanSize(reclaimable),
		titleStyle.Render(findings.HumanSize(m.selectedTotal())), filterNote, unreadable,
		dimStyle.Render("space select · a all safe · enter details · / filter · c clean · ? help · q quit")))
	return b.String()
}

func (m Model) viewDetail() string {
	f := m.rows[m.cursor].f
	prot := ""
	if f.Protected {
		prot = warnStyle.Render("\nPROTECTED — delete manually if you really want this gone")
	}
	return boxStyle.Render(fmt.Sprintf(
		"%s\n\npath   %s\nsize   %s (%d items)\nage    %s\nlevel  %s\n\nwhat   %s\ncost   %s%s\n\n%s",
		titleStyle.Render(displayPath(f.Path)), f.Path,
		findings.HumanSize(f.Size), f.Items,
		orDash(findings.Age(f.LastMod, time.Now())), f.Safety.String(),
		f.What, f.Cost, prot,
		dimStyle.Render("any key to close")))
}

func (m Model) viewConfirm() string {
	sel := m.selectedFindings()
	var b strings.Builder
	b.WriteString(titleStyle.Render("About to remove:") + "\n\n")
	max := 15
	for i, f := range sel {
		if i == max {
			b.WriteString(dimStyle.Render(fmt.Sprintf("… and %d more\n", len(sel)-max)))
			break
		}
		b.WriteString(fmt.Sprintf("  %s  %s\n", findings.HumanSize(f.Size), f.Path))
	}
	dest := safeStyle.Render("→ Move to Trash (restorable until you empty it)")
	if m.permanent {
		dest = warnStyle.Render("→ PERMANENT DELETE — cannot be undone")
		if m.armed {
			dest += warnStyle.Render("\n→ press y again to really delete")
		}
	}
	b.WriteString(fmt.Sprintf("\n%s\n%s\n\n%s",
		titleStyle.Render(findings.HumanSize(m.selectedTotal())+" total"), dest,
		dimStyle.Render("y confirm · esc back")))
	return boxStyle.Render(b.String())
}

func (m Model) viewDone() string {
	var freed int64
	var fails []clean.ItemResult
	for _, r := range m.results {
		if r.Err != nil {
			fails = append(fails, r)
		} else {
			freed += r.Freed
		}
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render(fmt.Sprintf("Freed %s", findings.HumanSize(freed))) + "\n")
	if !m.permanent {
		b.WriteString(dimStyle.Render("items are in Trash until you empty it\n"))
	}
	for _, f := range fails {
		b.WriteString(warnStyle.Render(fmt.Sprintf("failed: %s — %v\n", f.Path, f.Err)))
	}
	b.WriteString("\n" + dimStyle.Render("q quit"))
	return boxStyle.Render(b.String())
}

func displayPath(p string) string { return p }

// sizeBar renders an 8-cell bar proportional to the largest finding.
func sizeBar(size, max int64) string {
	if max <= 0 {
		return strings.Repeat("░", 8)
	}
	n := int(size * 8 / max)
	if n < 1 {
		n = 1
	}
	return strings.Repeat("█", n) + strings.Repeat("░", 8-n)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n+1:]
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/tui/ -v`
Expected: PASS (6 tests).

- [ ] **Step 5: Vet everything so far**

Run: `go vet ./... && go test ./...`
Expected: all packages PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/tui && git commit -m "feat(tui): four-screen bubbletea model with selection, filter, detail, confirm"
```

---

### Task 7: `cmd` wiring — flags, parseSize, channels, tea.Program

**Files:**
- Modify: `cmd/mini-cleanup/main.go` (replace the Task 1 stub entirely)
- Test: `cmd/mini-cleanup/main_test.go`

**Interfaces:**
- Consumes: everything from Tasks 2–6 (exact signatures listed in those tasks).
- Produces: the final binary. `parseSize(s string) (int64, error)` — 1000-based, accepts `"12345"`, `"500M"`, `"1.5G"`, `"2TB"` (case-insensitive, optional trailing B).

- [ ] **Step 1: Write the failing test (`cmd/mini-cleanup/main_test.go`)**

```go
package main

import "testing"

func TestParseSize(t *testing.T) {
	cases := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"1G", 1_000_000_000, false},
		{"500M", 500_000_000, false},
		{"1.5G", 1_500_000_000, false},
		{"2TB", 2_000_000_000_000, false},
		{"750k", 750_000, false},
		{"12345", 12345, false},
		{"abc", 0, true},
		{"", 0, true},
	}
	for _, c := range cases {
		got, err := parseSize(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("parseSize(%q) err = %v, wantErr %v", c.in, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("parseSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./cmd/mini-cleanup/`
Expected: FAIL (undefined: parseSize).

- [ ] **Step 3: Replace `cmd/mini-cleanup/main.go`**

```go
// Command mini-cleanup scans the disk for cleanable space and removes it
// safely through a TUI.
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"mini-cleanup/internal/clean"
	"mini-cleanup/internal/findings"
	"mini-cleanup/internal/rules"
	"mini-cleanup/internal/scan"
	"mini-cleanup/internal/tui"
)

// version is stamped at release time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	path := flag.String("path", "/", "root directory to scan")
	minSize := flag.String("min-size", "1G", "threshold for unrecognized items (e.g. 500M, 2G)")
	permanent := flag.Bool("permanent", false, "delete permanently instead of moving to Trash")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("mini-cleanup", version)
		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot determine home directory:", err)
		os.Exit(1)
	}
	threshold, err := parseSize(*minSize)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid --min-size:", err)
		os.Exit(1)
	}

	opts := scan.DefaultOptions(*path, home)
	opts.MinSize = threshold
	matcher := rules.NewMatcher(rules.Seed(), home)

	progCh := make(chan scan.Progress, 64)
	doneCh := make(chan scan.Result, 1)
	go func() {
		res := scan.Scan(opts, matcher, func(p scan.Progress) {
			select {
			case progCh <- p:
			default: // never block the walker on a slow UI
			}
		})
		// Mark Info findings under protected roots (spec §7).
		for i := range res.Findings {
			if res.Findings[i].Safety == findings.Info {
				res.Findings[i].Protected = clean.Blocked(res.Findings[i], home)
			}
		}
		doneCh <- res
	}()

	poll := func() tea.Msg {
		select {
		case p := <-progCh:
			return tui.ProgressMsg(p)
		case r := <-doneCh:
			return tui.ScanDoneMsg(r)
		}
	}

	mode := clean.ModeTrash
	if *permanent {
		mode = clean.ModePermanent
	}
	cleaner := &clean.Cleaner{Mode: mode, Home: home, Reverify: matcher.StillMatches}
	runClean := func(sel []findings.Finding) tea.Cmd {
		return func() tea.Msg {
			results := make([]clean.ItemResult, 0, len(sel))
			for _, f := range sel {
				results = append(results, cleaner.Remove(f))
			}
			return tui.CleanDoneMsg(results)
		}
	}

	prog := tea.NewProgram(tui.New(poll, runClean, *permanent), tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// parseSize parses human sizes 1000-based: "500M", "1.5G", "2TB", "12345".
func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, "B")
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'K':
		mult = 1_000
	case 'M':
		mult = 1_000_000
	case 'G':
		mult = 1_000_000_000
	case 'T':
		mult = 1_000_000_000_000
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("cannot parse size %q", s)
	}
	return int64(n * float64(mult)), nil
}
```

- [ ] **Step 4: Run all tests and build**

Run: `go test ./... && go vet ./... && go build -o mini-cleanup ./cmd/mini-cleanup && ./mini-cleanup --version`
Expected: all PASS; prints `mini-cleanup dev`.

- [ ] **Step 5: Smoke-run headless checks**

Run: `./mini-cleanup --min-size bogus; echo "exit=$?"`
Expected: `invalid --min-size...`, `exit=1`.

**NOTE:** the interactive TUI needs a real TTY. Full manual verification (scoped scan, selection, trash removal) is a **human checkpoint for Daniel** after this task — the executor must NOT attempt to drive the TUI, and must NOT run a cleanup against the real disk.

- [ ] **Step 6: Commit**

```bash
git add cmd && git commit -m "feat(cmd): wire scanner, rules, cleaner and tui behind flags"
```

---

### Task 8: Public-repo polish — README, CONTRIBUTING, CI, goreleaser

**Files:**
- Create: `README.md`, `CONTRIBUTING.md`, `.github/workflows/ci.yml`, `.goreleaser.yaml`

**Interfaces:**
- Consumes: the finished binary and rule format from earlier tasks.
- Produces: repo ready for `git push` to a public GitHub repo (Daniel creates the remote; do NOT push).

- [ ] **Step 1: Write `README.md`**

```markdown
# mini-cleanup

A macOS smart disk cleaner for your terminal. One command scans your disk and
shows everything cleanable — **explained**: what each item is, whether it is
worth cleaning, and what deleting it costs you. Anything big it does *not*
recognize is surfaced too, so nothing hides. Removal goes to the Trash by
default, so everything is restorable.

Built for developers: it knows about Xcode DerivedData, iOS simulators,
Gradle, node_modules, CocoaPods/SPM, cargo, pip, Docker VMs, Homebrew and
more — the gigabytes that generic cleaners can't explain.

## Install

Download the binary for your Mac (Apple Silicon or Intel) from
[Releases](../../releases), then:

```sh
chmod +x mini-cleanup && ./mini-cleanup
```

No runtime, no dependencies. Or build from source: `go build ./cmd/mini-cleanup`.

## Usage

```sh
mini-cleanup                 # scan the whole disk
mini-cleanup --path ~/dev    # scan one folder
mini-cleanup --min-size 500M # surface unrecognized items over 500 MB
mini-cleanup --permanent     # delete instead of moving to Trash
```

Keys: `j/k` move · `space` select · `a` select all safe · `enter` details ·
`/` filter · `c` clean selected · `q` quit.

## Safety model (read this)

- **Trash by default.** Items are moved to the Trash, never copied; restore
  anything until you empty it. `--permanent` requires double confirmation.
- **Explained, never opaque.** Every finding shows what it is and the cost of
  deleting it. Three levels: ♻ Safe (regenerates automatically), ⚠ Review
  (deletable with a real cost), ○ Info (unrecognized — never suggested).
- **Hard denylist.** Documents, Desktop, Pictures, Movies, Music,
  /Applications and system paths can never be deleted from this tool, no
  matter what a rule says.
- **Re-verified.** Every path is re-checked against its rule immediately
  before removal. Nothing is removed without the confirmation screen.

## Adding a rule

Detection rules are plain data — see [CONTRIBUTING.md](CONTRIBUTING.md).

## Roadmap

Linux rules · folder-size explorer for unknowns · brew tap · demo GIF
```

- [ ] **Step 2: Write `CONTRIBUTING.md`**

````markdown
# Contributing

The most valuable contribution is a new detection rule. Rules are data, not
code — one entry in `internal/rules/rules.go`:

```go
{ID: "unity-library", Category: "Unity", Match: []string{"**/Library"},
	Guards: []string{"Assets", "ProjectSettings"}, Safety: findings.Safe,
	What: "Unity import cache", Cost: "Unity re-imports assets on next open"},
```

Guidelines:

- `Match`: `~/`-prefixed exact paths, or `**/name` for per-project dirs.
- `Guards`: sibling files that prove the match (prevents false positives) —
  required for every `**/` rule.
- `Safety`: `Safe` only if the data regenerates with zero user action.
  Anything that resets state or loses data is `Review`.
- `What`/`Cost`: one short sentence each; `Cost` must say what the user pays
  after deleting.
- Add a test case in `internal/rules/rules_test.go` and update the count in
  `TestSeedIntegrity`.

Run `go test ./... && go vet ./...` before opening a PR.
````

- [ ] **Step 3: Write `.github/workflows/ci.yml`**

```yaml
name: ci
on:
  push:
    branches: [main]
    tags: ['v*']
  pull_request:
jobs:
  test:
    runs-on: macos-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: 'stable'
      - run: go vet ./...
      - run: go test -race ./...
  release:
    if: startsWith(github.ref, 'refs/tags/v')
    needs: test
    runs-on: macos-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v5
        with:
          go-version: 'stable'
      - uses: goreleaser/goreleaser-action@v6
        with:
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

- [ ] **Step 4: Write `.goreleaser.yaml`**

```yaml
version: 2
project_name: mini-cleanup
builds:
  - main: ./cmd/mini-cleanup
    binary: mini-cleanup
    env:
      - CGO_ENABLED=0
    goos:
      - darwin
    goarch:
      - amd64
      - arm64
    ldflags:
      - -s -w -X main.version={{.Version}}
archives:
  - formats: [tar.gz]
```

- [ ] **Step 5: Final verification**

Run: `go test ./... && go vet ./... && go build -o mini-cleanup ./cmd/mini-cleanup && ./mini-cleanup --version`
Expected: everything PASS, binary prints version.

- [ ] **Step 6: Commit**

```bash
git add README.md CONTRIBUTING.md .github .goreleaser.yaml
git commit -m "docs: README, CONTRIBUTING, CI and release pipeline"
```

**Before the eventual public push (Daniel's manual step, not the executor's):** rename the module to the real GitHub path (`go mod edit -module github.com/<handle>/mini-cleanup && find . -name '*.go' -exec sed -i '' 's|"mini-cleanup/internal|"github.com/<handle>/mini-cleanup/internal|g' {} +`), create the GitHub repo, add remote, push. The demo GIF is recorded manually (requires an interactive terminal).

---

## Post-plan checklist (for the orchestrator)

1. Daniel manually verifies the TUI end-to-end (scoped `--path` scan first, then real cleanup of something small).
2. Consider `superpowers:requesting-code-review` on the full diff before calling v1 done.






