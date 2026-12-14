// Command mini-cleanup scans the disk for cleanable space and either removes
// it safely through a TUI or reports it as JSON for non-interactive use.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// version is stamped at release time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

const (
	exitFail  = 1 // the run failed
	exitUsage = 2 // the invocation was wrong
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// config is one parsed, validated invocation.
type config struct {
	root      string
	home      string
	minSize   int64
	permanent bool
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mini-cleanup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("path", "/", "root directory to scan")
	minSize := fs.String("min-size", "1G", "threshold for unrecognized items (e.g. 500M, 2G)")
	permanent := fs.Bool("permanent", false, "delete permanently instead of moving to Trash")
	jsonOut := fs.Bool("json", false, "write a JSON report to stdout and exit; never cleans")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		// -h/--help is a successful request for usage, not a bad invocation;
		// flag's own ExitOnError exits 0 for it and scripts rely on that.
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}

	if *showVersion {
		fmt.Fprintln(stdout, "mini-cleanup", version)
		return 0
	}

	// --json never deletes, so combining it with --permanent means one of the
	// two flags cannot do what the caller expects. Say so loudly rather than
	// silently ignoring a flag that reads as destructive.
	if *jsonOut && *permanent {
		fmt.Fprintln(stderr, "--json only reports and never deletes, so --permanent cannot apply: drop one of them")
		return exitUsage
	}

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "cannot determine home directory:", err)
		return exitFail
	}
	threshold, err := parseSize(*minSize)
	if err != nil {
		fmt.Fprintln(stderr, "invalid --min-size:", err)
		return exitUsage
	}
	absPath, err := filepath.Abs(*path)
	if err != nil {
		fmt.Fprintln(stderr, "invalid --path:", err)
		return exitUsage
	}

	cfg := config{root: absPath, home: home, minSize: threshold, permanent: *permanent}
	if *jsonOut {
		return runReport(cfg, stdout, stderr)
	}
	return runTUI(cfg, stderr)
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
