// Command mini-cleanup scans the disk for cleanable space and removes it
// safely through a TUI.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danlniel/mini-cleanup/internal/clean"
	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/rules"
	"github.com/danlniel/mini-cleanup/internal/scan"
	"github.com/danlniel/mini-cleanup/internal/tui"
)

// version is stamped at release time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	path := flag.String("path", "/", "root directory to scan")
	minSize := flag.String("min-size", "1G", "threshold for unrecognized items (e.g. 500M, 2G)")
	permanent := flag.Bool("permanent", false, "delete permanently instead of moving to Trash")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("mini-cleanup", version)
		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot determine home directory:", err)
		os.Exit(1)
	}
	threshold, err := parseSize(*minSize)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid --min-size:", err)
		os.Exit(1)
	}
	absPath, err := filepath.Abs(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid --path:", err)
		os.Exit(1)
	}

	opts := scan.DefaultOptions(absPath, home)
	opts.MinSize = threshold
	matcher := rules.NewMatcher(rules.Seed(), home)

	progCh := make(chan scan.Progress, 64)
	doneCh := make(chan scan.Result, 1)
	go func() {
		res := scan.Scan(opts, matcher, func(p scan.Progress) {
			select {
			case progCh <- p:
			default: // never block the walker on a slow UI
			}
		})
		markProtected(&res, home)
		doneCh <- res
	}()

	poll := func() tea.Msg {
		select {
		case p := <-progCh:
			return tui.ProgressMsg(p)
		case r := <-doneCh:
			return tui.ScanDoneMsg(r)
		}
	}

	mode := clean.ModeTrash
	if *permanent {
		mode = clean.ModePermanent
	}
	cleaner := &clean.Cleaner{Mode: mode, Home: home, Reverify: matcher.StillMatches, CarvePaths: matcher.CarvePaths}
	runClean := func(sel []findings.Finding) tea.Cmd {
		return func() tea.Msg {
			results := make([]clean.ItemResult, 0, len(sel))
			for _, f := range sel {
				results = append(results, cleaner.Remove(f))
			}
			return tui.CleanDoneMsg(results)
		}
	}

	prog := tea.NewProgram(tui.New(poll, runClean, *permanent), tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// markProtected flags findings the cleaner would refuse, so the UI never
// offers them for selection.
func markProtected(res *scan.Result, home string) {
	for i := range res.Findings {
		res.Findings[i].Protected = clean.Blocked(res.Findings[i], home)
	}
}

// parseSize parses human sizes 1000-based: "500M", "1.5G", "2TB", "12345".
func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, "B")
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'K':
		mult = 1_000
	case 'M':
		mult = 1_000_000
	case 'G':
		mult = 1_000_000_000
	case 'T':
		mult = 1_000_000_000_000
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("cannot parse size %q", s)
	}
	return int64(n * float64(mult)), nil
}
