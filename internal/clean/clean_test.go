package clean

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danlniel/mini-cleanup/internal/findings"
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
		// containment (spec §7): the home dir itself and any ancestor of it
		// are blocked — deleting an ancestor of protected data deletes it.
		{findings.Finding{Path: home, RuleID: ""}, true},
		{findings.Finding{Path: filepath.Dir(home), RuleID: ""}, true},
		{findings.Finding{Path: "/Users/u/dev", RuleID: ""}, false},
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

func TestRemoveAggregateSkipsCarveOuts(t *testing.T) {
	work := t.TempDir()
	trash := t.TempDir()
	caches := filepath.Join(work, "Caches")
	mkdirWithFile(t, filepath.Join(caches, "com.some.app"))
	mkdirWithFile(t, filepath.Join(caches, "Homebrew"))
	brew := filepath.Join(caches, "Homebrew")

	c := &Cleaner{
		Mode: ModeTrash, Home: work, TrashDir: trash,
		CarvePaths: func(string) []string { return []string{brew} },
	}
	res := c.Remove(findings.Finding{RuleID: "app-caches", Path: caches, Size: 4})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if res.Freed != 4 {
		t.Errorf("Freed = %d, want 4", res.Freed)
	}
	// carved-out child must be kept in place
	if _, err := os.Stat(filepath.Join(brew, "data")); err != nil {
		t.Errorf("carved-out Homebrew child must be kept: %v", err)
	}
	// non-carved child must be removed (moved to trash)
	if _, err := os.Stat(filepath.Join(caches, "com.some.app")); !errors.Is(err, os.ErrNotExist) {
		t.Error("non-carved child must be removed from the aggregate dir")
	}
	if _, err := os.Stat(filepath.Join(trash, "com.some.app", "data")); err != nil {
		t.Errorf("non-carved child should have moved to trash: %v", err)
	}
	// the aggregate directory itself must remain
	if _, err := os.Stat(caches); err != nil {
		t.Errorf("aggregate dir itself must be kept: %v", err)
	}
}

func TestBlockedHardening(t *testing.T) {
	home := "/Users/u"
	cases := []struct {
		f    findings.Finding
		want bool
	}{
		// path traversal must not bypass the denylist
		{findings.Finding{Path: "/Users/u/Library/../Documents/x", RuleID: "node-modules"}, true},
		// relative paths are always blocked
		{findings.Finding{Path: "Documents/x", RuleID: ""}, true},
		// prefix boundary: sibling dirs sharing a prefix are NOT blocked
		{findings.Finding{Path: "/Applications2/tool", RuleID: ""}, false},
		{findings.Finding{Path: "/Users/u/DocumentsBackup/big", RuleID: ""}, false},
		// rule-matched finding under an absolute protected root stays blocked
		{findings.Finding{Path: "/Applications/Foo.app/Contents/cache", RuleID: "app-caches"}, true},
		// the filesystem root itself must never be operated on
		{findings.Finding{Path: "/", RuleID: ""}, true},
	}
	for _, c := range cases {
		if got := Blocked(c.f, home); got != c.want {
			t.Errorf("Blocked(%q, rule=%q) = %v, want %v", c.f.Path, c.f.RuleID, got, c.want)
		}
	}
}

func TestTrashDestProbeErrorSurfaces(t *testing.T) {
	work := t.TempDir()
	trash := filepath.Join(work, "trash")
	if err := os.MkdirAll(trash, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(work, "proj", "node_modules")
	mkdirWithFile(t, target)
	// existing entry, then make the trash dir unsearchable so the second
	// Lstat probe fails with a non-ENOENT error
	mkdirWithFile(t, filepath.Join(trash, "node_modules"))
	if err := os.Chmod(trash, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(trash, 0o755) })

	c := &Cleaner{Mode: ModeTrash, Home: work, TrashDir: trash}
	done := make(chan ItemResult, 1)
	go func() { done <- c.Remove(findings.Finding{Path: target, RuleID: "node-modules"}) }()
	select {
	case res := <-done:
		if res.Err == nil {
			t.Error("expected error when trash destination cannot be probed")
		}
		if _, err := os.Stat(target); err != nil {
			t.Error("target must be untouched on trash probe failure")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Remove hung — collision loop did not surface the error")
	}
}

// mkReadOnlyModCache builds the shape Go gives its module cache: files 0444
// inside directories 0555. Unlinking a child needs write+execute on its
// parent, so a plain os.RemoveAll stops partway with EACCES.
func mkReadOnlyModCache(t *testing.T, root string) {
	t.Helper()
	inner := filepath.Join(root, "pkg", "mod", "go.opencensus.io@v0.22.0", "trace")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		filepath.Join(root, "pkg", "mod", "go.opencensus.io@v0.22.0", "go.mod"),
		filepath.Join(inner, "trace.go"),
	} {
		if err := os.WriteFile(f, []byte("package x\n"), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	// Seal directories deepest-first, or the parent blocks the next chmod.
	dirs := []string{inner,
		filepath.Join(root, "pkg", "mod", "go.opencensus.io@v0.22.0"),
		filepath.Join(root, "pkg", "mod"),
		filepath.Join(root, "pkg"),
	}
	for _, d := range dirs {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	// Restore write permission at teardown so t.TempDir's own RemoveAll can
	// unlink the tree. Tolerates the tree having been deleted or moved.
	t.Cleanup(func() { _ = chmodDirsWritable(root) })
}

// A read-only Go module cache is exactly what the go-mod-cache and asdf/mise
// GOPATH rules point at. Permanent mode must not leave it half-deleted.
func TestRemovePermanentClearsReadOnlyModuleCache(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "gopath")
	mkReadOnlyModCache(t, target)

	// Guard: confirm the plain path really does fail, so this test keeps
	// testing the fix rather than a platform that stopped caring.
	if err := os.RemoveAll(target); err == nil {
		t.Skip("os.RemoveAll handled a read-only tree; nothing to regression-test")
	}

	c := &Cleaner{Mode: ModePermanent, Home: work}
	res := c.Remove(findings.Finding{Path: target, Size: 20, RuleID: "go-mod-cache"})
	if res.Err != nil {
		t.Fatalf("permanent remove of read-only tree: %v", res.Err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("target survived removal: %v", err)
	}
}

// Trash mode renames the top directory, so it never needed the fix — but it
// must keep working, and the moved tree must arrive intact.
func TestRemoveToTrashHandlesReadOnlyTree(t *testing.T) {
	trash := t.TempDir()
	work := t.TempDir()
	target := filepath.Join(work, "gopath")
	mkReadOnlyModCache(t, target)

	// The sealed tree lands under trash/, outside the fixture's own cleanup.
	t.Cleanup(func() { _ = chmodDirsWritable(trash) })

	c := &Cleaner{Mode: ModeTrash, Home: work, TrashDir: trash}
	res := c.Remove(findings.Finding{Path: target, Size: 20, RuleID: "go-mod-cache"})
	if res.Err != nil {
		t.Fatalf("trash remove of read-only tree: %v", res.Err)
	}
	if _, err := os.Lstat(filepath.Join(trash, "gopath", "pkg", "mod")); err != nil {
		t.Fatalf("tree did not arrive intact in trash: %v", err)
	}
}

// removeAllForce must not widen permissions or delete outside its argument.
func TestRemoveAllForceStaysInsideItsTree(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "victim")
	sibling := filepath.Join(work, "keep")
	mkReadOnlyModCache(t, target)
	mkdirWithFile(t, sibling)
	if err := os.Chmod(sibling, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sibling, 0o755) })

	if err := removeAllForce(target); err != nil {
		t.Fatalf("removeAllForce: %v", err)
	}
	fi, err := os.Stat(sibling)
	if err != nil {
		t.Fatalf("sibling removed or unreadable: %v", err)
	}
	if fi.Mode().Perm() != 0o555 {
		t.Errorf("sibling permissions changed to %o, want 555", fi.Mode().Perm())
	}
}
