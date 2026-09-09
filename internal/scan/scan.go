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

	"github.com/danlniel/mini-cleanup/internal/clean"
	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/rules"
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
		// /System/Volumes/Data and /System/Volumes/VM are firmlink mirrors of
		// the data volume/swap — walking them double-counts everything (§5).
		Skip: []string{"/Volumes", "/dev", "/System/Volumes/Data", "/System/Volumes/VM"},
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
		st := s.sizeOnly(p, skip)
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
					if r.PerChild {
						s.walkPerChild(full, r, skip)
						return // claimed: contributes nothing upward
					}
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
		// mu guards st against the sibling-subdir goroutines spawned above,
		// which also call st.add (under mu) concurrently with this file add.
		mu.Lock()
		st.add(stats{size: fi.Size(), items: 1, last: fi.ModTime()})
		mu.Unlock()
		n := s.files.Add(1)
		s.bytes.Add(fi.Size())
		if s.onProgress != nil && n%256 == 0 {
			s.onProgress(Progress{Files: n, Bytes: s.bytes.Load(), Current: dir})
		}
	}
	wg.Wait()
	return st
}

// sizeOnly walks sequentially for accounting only (SizedOnly tier). It honors
// the same skip set as the main walk so firmlink mirrors under a sized-only
// root (e.g. /System/Volumes/Data) are not double-counted (spec §5).
func (s *scanner) sizeOnly(dir string, skip map[string]bool) stats {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.unreadable.Add(1)
		return stats{}
	}
	var st stats
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if skip[full] || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			st.add(s.sizeOnly(full, skip))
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

// perChildMinSize is the floor for offering a PerChild child its own row. A
// disk cleaner exists to find gigabytes; nineteen 6 KB Xcode archive rows bury
// the nine that matter. Children below it still count toward the scan totals,
// and if NO child clears it the whole match is reported as a single finding.
// Injectable so tests can exercise the floor without writing tens of MB.
var perChildMinSize int64 = 10 << 20 // 10 MiB

// walkPerChild emits one finding per immediate subdirectory of dir, for rules
// that store one directory per version or per device (spec §4, PerChild).
//
// A single 32 GB "iOS DeviceSupport" row forces an all-or-nothing choice
// between nine OS versions; nine rows carrying their own age let the stale
// ones go and keep the device in daily use. The parent directory is claimed
// either way, so it contributes nothing upward.
//
// The N most recently modified children are downgraded to Review and say so.
// Loose files sitting directly in dir belong to no child; they are counted
// into the scan totals but are never offered for deletion. The same is true
// of children below perChildMinSize.
func (s *scanner) walkPerChild(dir string, r *rules.Rule, skip map[string]bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.unreadable.Add(1)
		return
	}
	var kids []findings.Finding
	var whole stats
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if skip[full] || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if !e.IsDir() {
			if fi, ferr := e.Info(); ferr == nil && !isDataless(fi) && !s.seenHardlink(fi) {
				s.files.Add(1)
				s.bytes.Add(fi.Size())
				whole.add(stats{size: fi.Size(), items: 1, last: fi.ModTime()})
			}
			continue
		}
		cst := s.walk(full, true, skip)
		whole.add(cst)
		if cst.size < perChildMinSize {
			continue // too small to be worth its own row; see perChildMinSize
		}
		kids = append(kids, findings.Finding{
			RuleID: r.ID, Category: r.Category, Path: full,
			Size: cst.size, Items: cst.items, LastMod: cst.last,
			Safety: r.Safety, What: r.What, Cost: r.Cost,
		})
	}

	// Nothing cleared the floor: fall back to one finding for the whole match,
	// so a directory made of many small children is still reported rather than
	// silently dropped.
	if len(kids) == 0 {
		if whole.size > 0 {
			s.addFinding(findings.Finding{
				RuleID: r.ID, Category: r.Category, Path: dir,
				Size: whole.size, Items: whole.items, LastMod: whole.last,
				Safety: r.Safety, What: r.What, Cost: r.Cost,
			})
		}
		return
	}
	// Newest first, so KeepNewest protects the ones still in use. Ties break
	// on path to keep output stable across runs.
	sort.Slice(kids, func(i, j int) bool {
		if kids[i].LastMod.Equal(kids[j].LastMod) {
			return kids[i].Path < kids[j].Path
		}
		return kids[i].LastMod.After(kids[j].LastMod)
	})
	for i := range kids {
		if i < r.KeepNewest {
			kids[i].Safety = findings.Review
			kids[i].What += " — most recently used of these; likely still needed"
		}
		s.addFinding(kids[i])
	}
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

	// never holds every path that must never be offered for deletion; a
	// candidate that contains (or equals) one of them is never kept (spec §5).
	never := clean.ProtectedPaths(s.opts.Home)
	sep := string(filepath.Separator)
	containsProtected := func(p string) bool {
		for _, pp := range never {
			if pp == p || strings.HasPrefix(pp, p+sep) {
				return true
			}
		}
		return false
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
		cp := containsProtected(p)
		// Descend when a child concentrates >= 80% of the size, OR when p is an
		// ancestor of protected data (which must never be kept). If p contains
		// protected data but has no candidate children, drop it entirely.
		if (maxKid*10 >= s.candidates[p].size*8 && len(kids) > 0) || cp {
			if cp && len(kids) == 0 {
				return
			}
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
