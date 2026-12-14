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

// withPerChildFloor shrinks the PerChild size floor for one test so fixtures
// can stay byte-scale instead of writing tens of megabytes.
func withPerChildFloor(t *testing.T, n int64) {
	t.Helper()
	prev := perChildMinSize
	perChildMinSize = n
	t.Cleanup(func() { perChildMinSize = prev })
}

// The shipped floor is what keeps a real Archives directory readable.
func TestPerChildFloorDefault(t *testing.T) {
	if perChildMinSize != 10<<20 {
		t.Errorf("perChildMinSize = %d, want 10 MiB", perChildMinSize)
	}
}

func findAllByRule(fs []findings.Finding, id string) []findings.Finding {
	var out []findings.Finding
	for _, f := range fs {
		if f.RuleID == id {
			out = append(out, f)
		}
	}
	return out
}

// A PerChild rule must emit one finding per version directory rather than one
// blob, so a stale iOS version can go while the device in daily use stays.
func TestScanPerChildEmitsOneFindingPerVersion(t *testing.T) {
	withPerChildFloor(t, 1000)
	root := t.TempDir()
	home := root
	ds := filepath.Join(home, "Library", "Developer", "Xcode", "iOS DeviceSupport")
	versions := map[string]int{
		"iPhone12,1 18.6.2 (22G100)": 5000,
		"iPhone12,1 18.5 (22F76)":    4000,
		"iPhone12,1 17.7 (21H16)":    3000,
	}
	for name, size := range versions {
		write(t, filepath.Join(ds, name, "Symbols", "lib.dylib"), size)
	}
	// A loose file directly in the parent belongs to no child.
	write(t, filepath.Join(ds, ".DS_Store"), 100)

	// Make 18.6.2 the most recently used one.
	old := time.Now().Add(-400 * 24 * time.Hour)
	for name := range versions {
		if strings.Contains(name, "18.6.2") {
			continue
		}
		if err := os.Chtimes(filepath.Join(ds, name, "Symbols", "lib.dylib"), old, old); err != nil {
			t.Fatal(err)
		}
	}

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 2}, m, nil)

	got := findAllByRule(res.Findings, "xcode-devicesupport")
	if len(got) != 3 {
		t.Fatalf("got %d device-support findings, want one per version (3)", len(got))
	}
	for _, f := range got {
		if f.Path == ds {
			t.Errorf("the parent directory must not be offered as a finding: %s", f.Path)
		}
		want := versions[filepath.Base(f.Path)]
		if int(f.Size) != want {
			t.Errorf("%s: Size = %d, want %d", filepath.Base(f.Path), f.Size, want)
		}
	}

	// KeepNewest:1 protects the version still in use; the rest stay Safe.
	var review, safe int
	for _, f := range got {
		switch f.Safety {
		case findings.Review:
			review++
			if !strings.Contains(f.Path, "18.6.2") {
				t.Errorf("wrong version downgraded to Review: %s", f.Path)
			}
			if !strings.Contains(f.What, "most recently used") {
				t.Errorf("Review row must say why it was kept, got %q", f.What)
			}
		case findings.Safe:
			safe++
		}
	}
	if review != 1 || safe != 2 {
		t.Errorf("got %d Review / %d Safe, want 1 / 2", review, safe)
	}
}

// Loose files beside the version directories are counted for scan totals but
// never offered for deletion.
func TestScanPerChildCountsLooseFilesWithoutOfferingThem(t *testing.T) {
	withPerChildFloor(t, 1000)
	root := t.TempDir()
	home := root
	ds := filepath.Join(home, "Library", "Developer", "Xcode", "iOS DeviceSupport")
	write(t, filepath.Join(ds, "iPhone12,1 18.6.2 (22G100)", "Symbols", "lib.dylib"), 5000)
	write(t, filepath.Join(ds, ".DS_Store"), 100)

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 1}, m, nil)

	if res.TotalBytes != 5100 {
		t.Errorf("TotalBytes = %d, want 5100 (loose file included in accounting)", res.TotalBytes)
	}
	for _, f := range res.Findings {
		if f.Path == filepath.Join(ds, ".DS_Store") {
			t.Error("a loose file must never become its own finding")
		}
	}
}

// Children too small to matter must not each get a row, but their bytes must
// still be accounted for.
func TestScanPerChildSkipsTrivialChildren(t *testing.T) {
	withPerChildFloor(t, 100_000)
	root := t.TempDir()
	home := root
	arch := filepath.Join(home, "Library", "Developer", "Xcode", "Archives")
	write(t, filepath.Join(arch, "2026-07-02", "app.xcarchive", "big.bin"), 400_000)
	for _, d := range []string{"2025-01-14", "2025-02-03", "2025-02-19"} {
		write(t, filepath.Join(arch, d, "note.txt"), 6000)
	}

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 2}, m, nil)

	got := findAllByRule(res.Findings, "xcode-archives")
	if len(got) != 1 {
		t.Fatalf("got %d archive findings, want only the one above the floor", len(got))
	}
	if filepath.Base(got[0].Path) != "2026-07-02" {
		t.Errorf("kept the wrong child: %s", got[0].Path)
	}
	if want := int64(400_000 + 18000); res.TotalBytes != want {
		t.Errorf("TotalBytes = %d, want %d (skipped children still counted)", res.TotalBytes, want)
	}
}

// If no child clears the floor the match must still be reported, as one
// finding for the whole directory, rather than vanishing.
func TestScanPerChildFallsBackToWholeMatch(t *testing.T) {
	withPerChildFloor(t, 100_000)
	root := t.TempDir()
	home := root
	arch := filepath.Join(home, "Library", "Developer", "Xcode", "Archives")
	for _, d := range []string{"2025-01-14", "2025-02-03", "2025-02-19"} {
		write(t, filepath.Join(arch, d, "note.txt"), 6000)
	}

	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 2}, m, nil)

	got := findAllByRule(res.Findings, "xcode-archives")
	if len(got) != 1 {
		t.Fatalf("got %d archive findings, want 1 whole-match fallback", len(got))
	}
	if got[0].Path != arch {
		t.Errorf("fallback Path = %s, want the match root %s", got[0].Path, arch)
	}
	if got[0].Size != 18000 {
		t.Errorf("fallback Size = %d, want 18000", got[0].Size)
	}
}

// An empty PerChild directory produces nothing at all.
func TestScanPerChildEmptyProducesNoFinding(t *testing.T) {
	root := t.TempDir()
	home := root
	arch := filepath.Join(home, "Library", "Developer", "Xcode", "Archives")
	if err := os.MkdirAll(arch, 0o755); err != nil {
		t.Fatal(err)
	}
	m := rules.NewMatcher(rules.Seed(), home)
	res := Scan(Options{Root: root, Home: home, MinSize: 1 << 40, Workers: 1}, m, nil)
	if got := findAllByRule(res.Findings, "xcode-archives"); len(got) != 0 {
		t.Errorf("empty match produced %d findings, want 0", len(got))
	}
}
