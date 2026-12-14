package rules

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danlniel/mini-cleanup/internal/findings"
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

func TestCarvePaths(t *testing.T) {
	m := testMatcher("/Users/u")
	// ~/Library/Caches aggregates several dev caches that each have their own
	// rule; those must be reported as carve-outs, sorted.
	got := m.CarvePaths("/Users/u/Library/Caches")
	// Wildcard rules (*.ShipIt, Google/AndroidStudio*) expand against the real
	// filesystem; /Users/u does not exist, so they contribute nothing here.
	want := []string{
		"/Users/u/Library/Caches/CocoaPods",
		"/Users/u/Library/Caches/Homebrew",
		"/Users/u/Library/Caches/Yarn",
		"/Users/u/Library/Caches/com.apple.dt.Xcode",
		"/Users/u/Library/Caches/composer",
		"/Users/u/Library/Caches/go-build",
		"/Users/u/Library/Caches/gopls",
		"/Users/u/Library/Caches/ms-playwright",
		"/Users/u/Library/Caches/node-gyp",
		"/Users/u/Library/Caches/org.swift.swiftpm",
		"/Users/u/Library/Caches/pip",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CarvePaths(Library/Caches) = %v, want %v", got, want)
	}
	// A leaf rule path has no exact rule children.
	if got := m.CarvePaths("/Users/u/Library/Caches/Homebrew"); len(got) != 0 {
		t.Errorf("Homebrew cache has no carve-outs, got %v", got)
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
	if len(Seed()) != 47 {
		t.Errorf("Seed() has %d rules, want 47", len(Seed()))
	}
	for _, r := range Seed() {
		if r.KeepNewest > 0 && !r.PerChild {
			t.Errorf("rule %q sets KeepNewest without PerChild", r.ID)
		}
		for _, m := range r.Match {
			if strings.HasPrefix(m, "**/") && len(r.Guards) == 0 {
				t.Errorf("glob rule %q has no Guards", r.ID)
			}
		}
	}
}

// A wildcard segment resolves against the filesystem at matcher construction,
// so version-per-directory caches get one exact match each.
func TestWildcardSegmentExpansion(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"1.17.13", "1.22.9"} {
		if err := os.MkdirAll(filepath.Join(home, ".asdf/installs/golang", v, "packages"), 0o755); err != nil {
			t.Fatal(err)
		}
		// A sibling that must NOT match: the toolchain itself.
		if err := os.MkdirAll(filepath.Join(home, ".asdf/installs/golang", v, "go"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := NewMatcher(Seed(), home)
	for _, v := range []string{"1.17.13", "1.22.9"} {
		p := filepath.Join(home, ".asdf/installs/golang", v, "packages")
		if r := m.MatchDir(p, nil, false); r == nil || r.ID != "toolchain-gopath" {
			t.Errorf("MatchDir(%s) = %+v, want toolchain-gopath", p, r)
		}
		p = filepath.Join(home, ".asdf/installs/golang", v, "go")
		if r := m.MatchDir(p, nil, false); r != nil {
			t.Errorf("the toolchain itself must not match, got %+v", r)
		}
	}
}

// A wildcard that matches nothing must not turn into a match-everything rule.
func TestWildcardWithNoMatchesIsInert(t *testing.T) {
	home := t.TempDir()
	m := NewMatcher(Seed(), home)
	for _, p := range []string{
		filepath.Join(home, ".asdf/installs/golang/1.22.9/packages"),
		filepath.Join(home, "Library/Caches/Google/AndroidStudio2024.2"),
		filepath.Join(home, "Library/Caches/anything.ShipIt"),
	} {
		if r := m.MatchDir(p, nil, false); r != nil {
			t.Errorf("MatchDir(%s) = %+v, want nil (nothing existed at expansion time)", p, r)
		}
	}
}
