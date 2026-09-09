package rules

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/danlniel/mini-cleanup/internal/findings"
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
}

// NewMatcher expands ~-prefixed rule paths against home and indexes rules.
//
// Three Match forms are supported:
//   - "**/name"                  suffix glob, matched anywhere (needs Guards)
//   - "~/a/b"                    one exact path
//   - "~/a/*/c", "~/a/Studio*"   a wildcard segment, expanded against the
//     filesystem NOW into zero or more exact paths
//
// The wildcard form exists for caches that live one directory per version:
// ~/.asdf/installs/golang/*/packages, ~/Library/Caches/Google/AndroidStudio*.
// It is resolved eagerly, so a directory created after the scan starts is not
// matched — acceptable, since the scan that follows would not see it either.
func NewMatcher(rs []Rule, home string) *Matcher {
	m := &Matcher{exact: map[string]*Rule{}, byID: map[string]*Rule{}}
	for i := range rs {
		r := &rs[i]
		m.byID[r.ID] = r
		for _, pat := range r.Match {
			if strings.HasPrefix(pat, "**/") {
				m.globs = append(m.globs, globEntry{base: strings.TrimPrefix(pat, "**/"), rule: r})
				continue
			}
			for _, p := range expandExact(pat, home) {
				m.exact[p] = r
			}
		}
	}
	return m
}

// expandExact turns one non-"**/" pattern into the exact paths it names.
// Without a wildcard that is the path itself, whether or not it exists;
// with one it is whatever the filesystem currently has.
func expandExact(pat, home string) []string {
	full := expand(pat, home)
	if !strings.ContainsAny(full, "*?[") {
		return []string{full}
	}
	hits, err := filepath.Glob(full)
	if err != nil {
		return nil // malformed pattern: match nothing rather than everything
	}
	out := hits[:0]
	for _, h := range hits {
		if fi, err := os.Lstat(h); err == nil && fi.IsDir() {
			out = append(out, h)
		}
	}
	return out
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

// CarvePaths returns the exact-rule paths lying strictly under path —
// carve-outs an aggregate finding's removal must skip.
func (m *Matcher) CarvePaths(path string) []string {
	prefix := path + string(filepath.Separator)
	var out []string
	for p := range m.exact {
		if strings.HasPrefix(p, prefix) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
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
