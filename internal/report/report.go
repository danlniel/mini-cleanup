// Package report renders a scan result as a JSON document for non-interactive
// use: SSH, CI, scripts and agents, where the TUI cannot run.
package report

import (
	"encoding/json"
	"io"
	"time"

	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/scan"
)

// Meta is the run context that is not derivable from the scan result.
type Meta struct {
	ToolVersion  string
	GeneratedAt  time.Time
	ScannedPath  string
	MinSizeBytes int64
}

// Report is the whole JSON document.
type Report struct {
	ToolVersion  string    `json:"tool_version"`
	GeneratedAt  time.Time `json:"generated_at"`
	ScannedPath  string    `json:"scanned_path"`
	MinSizeBytes int64     `json:"min_size_bytes"`
	Totals       Totals    `json:"totals"`
	// Unreadable counts directories the scan could not open. When it is
	// non-zero every size in this document is a lower bound, so a consumer
	// that ignores it can silently under-report a full disk.
	Unreadable int       `json:"unreadable"`
	Findings   []Finding `json:"findings"`
}

// Totals aggregates every row in the report.
type Totals struct {
	Count    int           `json:"count"`
	Bytes    int64         `json:"bytes"`
	Human    string        `json:"human"`
	BySafety []SafetyTotal `json:"by_safety"`
}

// SafetyTotal is one per-safety subtotal.
type SafetyTotal struct {
	Safety string `json:"safety"`
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
	Human  string `json:"human"`
}

// Finding is one row of the report.
type Finding struct {
	RuleID       string     `json:"rule_id"`
	Category     string     `json:"category"`
	Path         string     `json:"path"`
	SizeBytes    int64      `json:"size_bytes"`
	SizeHuman    string     `json:"size_human"`
	Items        int        `json:"items"`
	LastModified *time.Time `json:"last_modified,omitempty"`
	Age          string     `json:"age"`
	Safety       string     `json:"safety"`
	What         string     `json:"what"`
	Cost         string     `json:"cost"`
	Protected    bool       `json:"protected"`
}

// Build converts a scan result into a Report. Row order comes from
// findings.GroupAndSort (Safe -> Review -> Info, size-desc within a group), so
// the JSON matches what the TUI shows: same data, same order, different
// renderer. Totals cover every row in the document, including Info; the
// per-safety subtotals are what separate reclaimable space from user data.
func Build(res scan.Result, meta Meta) Report {
	r := Report{
		ToolVersion:  meta.ToolVersion,
		GeneratedAt:  meta.GeneratedAt,
		ScannedPath:  meta.ScannedPath,
		MinSizeBytes: meta.MinSizeBytes,
		Unreadable:   res.Unreadable,
		Findings:     make([]Finding, 0, len(res.Findings)),
	}

	groups := findings.GroupAndSort(res.Findings)
	r.Totals.BySafety = make([]SafetyTotal, 0, len(groups))
	for _, g := range groups {
		r.Totals.BySafety = append(r.Totals.BySafety, SafetyTotal{
			Safety: g.Safety.String(),
			Count:  len(g.Findings),
			Bytes:  g.Total,
			Human:  findings.HumanSize(g.Total),
		})
		for _, f := range g.Findings {
			r.Findings = append(r.Findings, row(f, meta.GeneratedAt))
		}
		r.Totals.Count += len(g.Findings)
		r.Totals.Bytes += g.Total
	}
	r.Totals.Human = findings.HumanSize(r.Totals.Bytes)
	return r
}

// row converts one finding. Empty rule_id and age are meaningful (unrecognized
// item, unknown-or-recent mtime) and are emitted rather than omitted; an
// unknown last_modified is dropped instead of encoding as year 0001.
func row(f findings.Finding, now time.Time) Finding {
	out := Finding{
		RuleID:    f.RuleID,
		Category:  f.Category,
		Path:      f.Path,
		SizeBytes: f.Size,
		SizeHuman: findings.HumanSize(f.Size),
		Items:     f.Items,
		Age:       findings.Age(f.LastMod, now),
		Safety:    f.Safety.String(),
		What:      f.What,
		Cost:      f.Cost,
		Protected: f.Protected,
	}
	if !f.LastMod.IsZero() {
		lastMod := f.LastMod
		out.LastModified = &lastMod
	}
	return out
}

// Encode writes r to w as a single indented JSON document, newline-terminated.
func Encode(w io.Writer, r Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
