// Package clean removes findings safely: Trash by default, hard denylist,
// re-verification before every removal.
package clean

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/danlniel/mini-cleanup/internal/findings"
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

// ProtectedPaths returns every absolute path Blocked treats as protected,
// including the home directory itself.
func ProtectedPaths(home string) []string {
	out := []string{home}
	for _, r := range homeProtected {
		out = append(out, filepath.Join(home, r))
	}
	return append(out, absProtected...)
}

// Blocked reports whether removing f is forbidden (spec §7). ~/Library is
// blocked only for unrecognized findings; rule-matched paths there are fine.
// Protection is bidirectional: a path is blocked if it lies UNDER a protected
// root or if it CONTAINS (is an ancestor of / equals) one — including home.
func Blocked(f findings.Finding, home string) bool {
	p := filepath.Clean(f.Path)
	if !filepath.IsAbs(p) {
		return true // never operate on relative or malformed paths
	}
	if p == "/" {
		return true // never operate on the filesystem root
	}
	under := func(root string) bool {
		return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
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
	// Reverse containment: refuse anything that is (or is an ancestor of) a
	// protected root — deleting an ancestor of protected data deletes it.
	for _, pp := range ProtectedPaths(home) {
		if pp == p || strings.HasPrefix(pp, p+string(filepath.Separator)) {
			return true
		}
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
	// CarvePaths returns exact-rule paths carved out of an aggregate finding
	// (spec §4): when non-empty for a finding, its removal deletes CONTENTS
	// entry-by-entry, keeps the directory, and skips those carve paths. nil =
	// no carve-outs (whole-finding removal).
	CarvePaths func(path string) []string
}

// Remove deletes one finding. Order: Blocked → existence check → Reverify →
// trash-rule special case → mode-specific removal.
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

	// Aggregate removal with carve-outs (spec §4): remove the finding's
	// CONTENTS entry-by-entry, keep the directory itself, and skip any entry
	// that is (or is an ancestor of) a carved-out rule path. An aggregate's
	// removal must never touch what its Size excludes.
	if f.RuleID != "" && c.CarvePaths != nil {
		if carves := c.CarvePaths(f.Path); len(carves) > 0 {
			entries, err := os.ReadDir(f.Path)
			if err != nil {
				res.Err = err
				return res
			}
			sep := string(filepath.Separator)
			for _, e := range entries {
				entry := filepath.Join(f.Path, e.Name())
				skip := false
				for _, cp := range carves {
					if cp == entry || strings.HasPrefix(cp, entry+sep) {
						skip = true
						break
					}
				}
				if skip {
					continue
				}
				if err := c.removeEntry(entry); err != nil {
					res.Err = err
					return res
				}
			}
			res.Freed = f.Size
			return res
		}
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

// removeEntry removes one path according to Mode: trash-rename for ModeTrash,
// direct removal for ModePermanent.
func (c *Cleaner) removeEntry(path string) error {
	if c.Mode == ModePermanent {
		return os.RemoveAll(path)
	}
	dest, err := c.trashDest(path)
	if err != nil {
		return err
	}
	return os.Rename(path, dest)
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
		_, err := os.Lstat(dest)
		if os.IsNotExist(err) {
			return dest, nil
		}
		if err != nil {
			return "", fmt.Errorf("cannot probe trash destination %s: %w", dest, err)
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
