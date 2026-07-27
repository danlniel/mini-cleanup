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
