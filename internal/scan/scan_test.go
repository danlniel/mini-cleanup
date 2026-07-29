package scan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/rules"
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

func TestScanNeverEmitsProtectedAncestor(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	docs := filepath.Join(home, "Documents")
	other := filepath.Join(home, "other")
	// A large blob inside a protected root (~/Documents) and a small sibling
	// outside it. The scanner must NEVER surface root, home, or Documents (all
	// ancestors of / equal to protected data) as an Info finding — spec §5/§7.
	write(t, filepath.Join(docs, "big"), 10000)
	write(t, filepath.Join(other, "small"), 100)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 5000, Workers: 1}, m, nil)

	sep := string(filepath.Separator)
	for _, f := range res.Findings {
		if f.Safety != findings.Info {
			continue
		}
		// forbidden: the scan root, home, Documents itself, or any proper
		// ancestor of Documents (all protect data below them).
		if f.Path == root || f.Path == home || f.Path == docs ||
			strings.HasPrefix(docs, f.Path+sep) {
			t.Errorf("protected ancestor surfaced as Info finding: %s", f.Path)
		}
		// anything that does surface may only be at/below the non-protected
		// sibling.
		if f.Path != other && !strings.HasPrefix(f.Path, other+sep) {
			t.Errorf("Info finding outside %s: %s", other, f.Path)
		}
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

func TestSizedOnlyHonorsSkip(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	sys := filepath.Join(root, "sys")
	write(t, filepath.Join(sys, "real"), 8000)
	mirror := filepath.Join(sys, "Volumes", "Data")
	write(t, filepath.Join(mirror, "dup"), 50000)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 5000, Workers: 1,
		SizedOnly: []string{sys}, Skip: []string{mirror}}, m, nil)

	if res.TotalBytes != 8000 {
		t.Errorf("skipped mirror was walked: TotalBytes = %d, want 8000", res.TotalBytes)
	}
	for _, f := range res.Findings {
		if f.Category == "macOS system" && f.Size != 8000 {
			t.Errorf("sized-only finding includes skipped mirror: Size = %d, want 8000", f.Size)
		}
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
