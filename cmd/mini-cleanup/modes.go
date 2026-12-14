package main

// The two things mini-cleanup can do with a scan: render it interactively, or
// print it as JSON. Kept out of main.go so the entry point stays a thin
// parse-and-dispatch.

import (
	"fmt"
	"io"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danlniel/mini-cleanup/internal/clean"
	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/report"
	"github.com/danlniel/mini-cleanup/internal/rules"
	"github.com/danlniel/mini-cleanup/internal/scan"
	"github.com/danlniel/mini-cleanup/internal/tui"
)

// runReport scans and writes one JSON document to stdout. It constructs
// neither a tea.Program nor a clean.Cleaner, which is what lets it run with no
// controlling terminal — over SSH, in CI, or from a script — and what
// guarantees it cannot delete anything.
func runReport(cfg config, stdout, stderr io.Writer) int {
	// A report is consumed by scripts, which cannot tell an empty document
	// apart from a mistyped path the way a person reading the TUI can. Fail
	// instead of reporting a clean disk that was never looked at.
	switch fi, err := os.Stat(cfg.root); {
	case err != nil:
		fmt.Fprintln(stderr, "cannot scan --path:", err)
		return exitFail
	case !fi.IsDir():
		fmt.Fprintf(stderr, "--path is not a directory: %s\n", cfg.root)
		return exitFail
	}

	// No progress callback: a heartbeat on stdout would corrupt the document,
	// and keeping stderr quiet makes the contract simply "stdout is JSON".
	res := scanOnce(cfg, rules.NewMatcher(rules.Seed(), cfg.home), nil)

	rep := report.Build(res, report.Meta{
		ToolVersion:  version,
		GeneratedAt:  time.Now(),
		ScannedPath:  cfg.root,
		MinSizeBytes: cfg.minSize,
	})
	if err := report.Encode(stdout, rep); err != nil {
		fmt.Fprintln(stderr, "cannot write report:", err)
		return exitFail
	}
	return 0
}

// runTUI is a package var so tests can assert that the --json path never
// reaches it: building a tea.Program is what opens /dev/tty and fails headless.
var runTUI = func(cfg config, stderr io.Writer) int {
	matcher := rules.NewMatcher(rules.Seed(), cfg.home)

	progCh := make(chan scan.Progress, 64)
	doneCh := make(chan scan.Result, 1)
	go func() {
		doneCh <- scanOnce(cfg, matcher, func(p scan.Progress) {
			select {
			case progCh <- p:
			default: // never block the walker on a slow UI
			}
		})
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
	if cfg.permanent {
		mode = clean.ModePermanent
	}
	cleaner := &clean.Cleaner{Mode: mode, Home: cfg.home, Reverify: matcher.StillMatches, CarvePaths: matcher.CarvePaths}
	runClean := func(sel []findings.Finding) tea.Cmd {
		return func() tea.Msg {
			results := make([]clean.ItemResult, 0, len(sel))
			for _, f := range sel {
				results = append(results, cleaner.Remove(f))
			}
			return tui.CleanDoneMsg(results)
		}
	}

	prog := tea.NewProgram(tui.New(poll, runClean, cfg.permanent), tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return exitFail
	}
	return 0
}

// scanOnce runs one full scan and flags findings the cleaner would refuse.
func scanOnce(cfg config, m *rules.Matcher, onProgress func(scan.Progress)) scan.Result {
	opts := scan.DefaultOptions(cfg.root, cfg.home)
	opts.MinSize = cfg.minSize
	res := scan.Scan(opts, m, onProgress)
	markProtected(&res, cfg.home)
	return res
}

// markProtected flags findings the cleaner would refuse, so the UI never
// offers them for selection and the JSON report says which rows are off limits.
func markProtected(res *scan.Result, home string) {
	for i := range res.Findings {
		res.Findings[i].Protected = clean.Blocked(res.Findings[i], home)
	}
}
