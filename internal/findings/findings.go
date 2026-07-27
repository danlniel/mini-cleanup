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
