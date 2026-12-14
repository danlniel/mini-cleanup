package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/report"
	"github.com/danlniel/mini-cleanup/internal/scan"
)

func TestMarkProtected(t *testing.T) {
	home := "/Users/u"
	res := &scan.Result{Findings: []findings.Finding{
		{Path: "/Users/u/Documents/proj", Safety: findings.Safe, RuleID: ""}, // under a protected root
		{Path: "/Users/u/dev/big", Safety: findings.Info, RuleID: ""},        // outside → deletable
		{Path: "/Users/u", Safety: findings.Info, RuleID: ""},                // home itself → protected
	}}
	markProtected(res, home)
	want := []bool{true, false, true}
	for i, w := range want {
		if res.Findings[i].Protected != w {
			t.Errorf("Findings[%d] (%s).Protected = %v, want %v",
				i, res.Findings[i].Path, res.Findings[i].Protected, w)
		}
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"1G", 1_000_000_000, false},
		{"500M", 500_000_000, false},
		{"1.5G", 1_500_000_000, false},
		{"2TB", 2_000_000_000_000, false},
		{"750k", 750_000, false},
		{"12345", 12345, false},
		{"abc", 0, true},
		{"", 0, true},
	}
	for _, c := range cases {
		got, err := parseSize(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("parseSize(%q) err = %v, wantErr %v", c.in, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("parseSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// --- --json report mode ---

func TestRunJSONWithPermanentIsRejected(t *testing.T) {
	stubTUI(t)
	var stdout, stderr bytes.Buffer

	code := run([]string{"--json", "--permanent"}, &stdout, &stderr)

	if code == 0 {
		t.Errorf("exit code = 0, want non-zero for --json --permanent")
	}
	if stderr.Len() == 0 {
		t.Error("nothing on stderr; the conflict must be explained")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestRunJSONRejectsBadMinSize(t *testing.T) {
	stubTUI(t)
	var stdout, stderr bytes.Buffer

	code := run([]string{"--json", "--min-size", "banana"}, &stdout, &stderr)

	if code == 0 {
		t.Error("exit code = 0, want non-zero for an unparseable --min-size")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "min-size") {
		t.Errorf("stderr = %q, want it to mention min-size", stderr.String())
	}
}

func TestRunJSONWritesOneJSONDocumentToStdout(t *testing.T) {
	stubTUI(t)
	root := jsonTestTree(t)
	var stdout, stderr bytes.Buffer

	code := run([]string{"--json", "--path", root, "--min-size", "500M"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty so stdout stays pipeable", stderr.String())
	}

	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	var rep report.Report
	if err := dec.Decode(&rep); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, stdout.String())
	}
	if dec.More() {
		t.Errorf("stdout carries more than one JSON document:\n%s", stdout.String())
	}

	if rep.ScannedPath != root {
		t.Errorf("scanned_path = %q, want %q", rep.ScannedPath, root)
	}
	if rep.MinSizeBytes != 500_000_000 {
		t.Errorf("min_size_bytes = %d, want 500000000", rep.MinSizeBytes)
	}
	if rep.ToolVersion == "" {
		t.Error("tool_version is empty")
	}
	if rep.GeneratedAt.IsZero() {
		t.Error("generated_at is zero")
	}

	var nm *report.Finding
	for i := range rep.Findings {
		if rep.Findings[i].RuleID == "node-modules" {
			nm = &rep.Findings[i]
		}
	}
	if nm == nil {
		t.Fatalf("no node-modules finding in report:\n%s", stdout.String())
	}
	if nm.SizeBytes != 8000 {
		t.Errorf("node-modules size_bytes = %d, want 8000", nm.SizeBytes)
	}
	if nm.Safety != "Safe" {
		t.Errorf("node-modules safety = %q, want %q", nm.Safety, "Safe")
	}
	if nm.SizeHuman != "8.0 KB" {
		t.Errorf("node-modules size_human = %q, want %q", nm.SizeHuman, "8.0 KB")
	}
	if rep.Totals.Count != len(rep.Findings) {
		t.Errorf("totals.count = %d, want %d", rep.Totals.Count, len(rep.Findings))
	}
}

func TestRunJSONNeverConstructsTUI(t *testing.T) {
	called := stubTUI(t)
	root := jsonTestTree(t)
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--json", "--path", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr.String())
	}
	if *called {
		t.Error("--json reached runTUI; it must never build a tea.Program or a clean.Cleaner")
	}
}

func TestRunWithoutJSONUsesTUI(t *testing.T) {
	called := stubTUI(t)
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--path", jsonTestTree(t)}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !*called {
		t.Error("the default path did not reach runTUI; TUI behaviour changed")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty on the TUI path", stdout.String())
	}
}

func TestRunVersion(t *testing.T) {
	stubTUI(t)
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "mini-cleanup") {
		t.Errorf("stdout = %q, want the version line", stdout.String())
	}
}

// stubTUI replaces runTUI for the duration of the test and returns a flag
// reporting whether it was reached, so tests never open a real terminal.
func stubTUI(t *testing.T) *bool {
	t.Helper()
	orig := runTUI
	called := false
	runTUI = func(config, io.Writer) int {
		called = true
		return 0
	}
	t.Cleanup(func() { runTUI = orig })
	return &called
}

// jsonTestTree builds a scannable tree with one guarded node_modules, matching
// the fixtures in internal/scan.
func jsonTestTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "app", "package.json"), 10)
	writeFile(t, filepath.Join(root, "app", "node_modules", "dep", "index.js"), 5000)
	writeFile(t, filepath.Join(root, "app", "node_modules", "dep", "sub", "x.js"), 3000)
	return root
}

func writeFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunHelpExitsZero(t *testing.T) {
	stubTUI(t)
	var stdout, stderr bytes.Buffer

	// --help is a successful request for usage, not a bad invocation. Scripts
	// and packaging checks rely on it exiting 0.
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "-json") {
		t.Errorf("usage does not mention -json:\n%s", stderr.String())
	}
}

func TestRunJSONRejectsMissingPath(t *testing.T) {
	stubTUI(t)
	missing := filepath.Join(t.TempDir(), "no-such-dir")
	var stdout, stderr bytes.Buffer

	code := run([]string{"--json", "--path", missing}, &stdout, &stderr)

	if code == 0 {
		t.Error("exit code = 0; a caller cannot tell a typo from a clean disk")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), missing) {
		t.Errorf("stderr = %q, want it to name the path", stderr.String())
	}
}

func TestRunJSONRejectsNonDirectoryPath(t *testing.T) {
	stubTUI(t)
	file := filepath.Join(t.TempDir(), "a-file")
	writeFile(t, file, 10)
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--json", "--path", file}, &stdout, &stderr); code == 0 {
		t.Error("exit code = 0 for a --path that is a file, want non-zero")
	}
}
