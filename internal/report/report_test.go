package report

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/scan"
)

// wib matches the author's zone, so generated_at keeps a real offset.
var wib = time.FixedZone("WIB", 7*60*60)

var testNow = time.Date(2026, 9, 8, 16, 30, 0, 0, wib)

func testMeta() Meta {
	return Meta{
		ToolVersion:  "dev",
		GeneratedAt:  testNow,
		ScannedPath:  "/Users/u",
		MinSizeBytes: 500_000_000,
	}
}

func paths(r Report) []string {
	got := make([]string, 0, len(r.Findings))
	for _, f := range r.Findings {
		got = append(got, f.Path)
	}
	return got
}

func TestBuildOrdersSafeReviewInfoThenSizeDesc(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/info-small", Size: 10, Safety: findings.Info},
		{Path: "/review-big", Size: 500, Safety: findings.Review},
		{Path: "/safe-small", Size: 20, Safety: findings.Safe},
		{Path: "/info-big", Size: 40, Safety: findings.Info},
		{Path: "/safe-big", Size: 30, Safety: findings.Safe},
		{Path: "/review-small", Size: 400, Safety: findings.Review},
	}}
	want := []string{
		"/safe-big", "/safe-small",
		"/review-big", "/review-small",
		"/info-big", "/info-small",
	}
	if got := paths(Build(res, testMeta())); !reflect.DeepEqual(got, want) {
		t.Errorf("row order = %v, want %v", got, want)
	}
}

func TestBuildTotalsAndPerSafetySubtotals(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/a", Size: 30, Safety: findings.Safe},
		{Path: "/b", Size: 20, Safety: findings.Safe},
		{Path: "/c", Size: 11_000_000_000, Safety: findings.Info},
	}}
	r := Build(res, testMeta())

	if r.Totals.Count != 3 {
		t.Errorf("Totals.Count = %d, want 3", r.Totals.Count)
	}
	if want := int64(11_000_000_050); r.Totals.Bytes != want {
		t.Errorf("Totals.Bytes = %d, want %d", r.Totals.Bytes, want)
	}
	if want := "11.0 GB"; r.Totals.Human != want {
		t.Errorf("Totals.Human = %q, want %q", r.Totals.Human, want)
	}

	// Review has no findings, so it is omitted — consistent with GroupAndSort.
	want := []SafetyTotal{
		{Safety: "Safe", Count: 2, Bytes: 50, Human: "50 B"},
		{Safety: "Info", Count: 1, Bytes: 11_000_000_000, Human: "11.0 GB"},
	}
	if !reflect.DeepEqual(r.Totals.BySafety, want) {
		t.Errorf("Totals.BySafety = %+v, want %+v", r.Totals.BySafety, want)
	}
}

func TestBuildTotalsSumOfSubtotals(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/a", Size: 7, Safety: findings.Safe},
		{Path: "/b", Size: 11, Safety: findings.Review},
		{Path: "/c", Size: 13, Safety: findings.Info},
		{Path: "/d", Size: 17, Safety: findings.Safe},
	}}
	r := Build(res, testMeta())

	var count int
	var bytes int64
	for _, s := range r.Totals.BySafety {
		count += s.Count
		bytes += s.Bytes
	}
	if count != r.Totals.Count {
		t.Errorf("subtotal counts sum to %d, Totals.Count = %d", count, r.Totals.Count)
	}
	if bytes != r.Totals.Bytes {
		t.Errorf("subtotal bytes sum to %d, Totals.Bytes = %d", bytes, r.Totals.Bytes)
	}
}

func TestBuildEmptyFindingSetIsStillValid(t *testing.T) {
	r := Build(scan.Result{}, testMeta())

	if r.Totals.Count != 0 || r.Totals.Bytes != 0 {
		t.Errorf("Totals = %+v, want zeroed", r.Totals)
	}
	if want := "0 B"; r.Totals.Human != want {
		t.Errorf("Totals.Human = %q, want %q", r.Totals.Human, want)
	}
	if r.Findings == nil {
		t.Error("Findings is nil; want non-nil so it encodes as [] not null")
	}
	if r.Totals.BySafety == nil {
		t.Error("BySafety is nil; want non-nil so it encodes as [] not null")
	}

	var buf bytes.Buffer
	if err := Encode(&buf, r); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("empty report is not valid JSON: %v\n%s", err, buf.String())
	}
	if got, ok := doc["findings"].([]any); !ok || len(got) != 0 {
		t.Errorf(`findings = %v, want []`, doc["findings"])
	}
}

func TestBuildCopiesEveryFindingField(t *testing.T) {
	lastMod := testNow.AddDate(0, 0, -35)
	res := scan.Result{Findings: []findings.Finding{{
		RuleID:    "gitlab-runner-cache",
		Category:  "CI",
		Path:      "/Users/u/cache/edot/esuite",
		Size:      26_000_000_000,
		Items:     128431,
		LastMod:   lastMod,
		Safety:    findings.Safe,
		What:      "GitLab runner job cache",
		Cost:      "next CI job re-downloads dependencies",
		Protected: false,
	}}}
	r := Build(res, testMeta())
	got := r.Findings[0]

	want := Finding{
		RuleID:       "gitlab-runner-cache",
		Category:     "CI",
		Path:         "/Users/u/cache/edot/esuite",
		SizeBytes:    26_000_000_000,
		SizeHuman:    "26.0 GB",
		Items:        128431,
		LastModified: &lastMod,
		Age:          "untouched for 35 days",
		Safety:       "Safe",
		What:         "GitLab runner job cache",
		Cost:         "next CI job re-downloads dependencies",
		Protected:    false,
	}
	if got.LastModified == nil || !got.LastModified.Equal(lastMod) {
		t.Errorf("LastModified = %v, want %v", got.LastModified, lastMod)
	}
	got.LastModified, want.LastModified = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Finding = %+v\nwant %+v", got, want)
	}
}

func TestBuildKeepsEmptyRuleIDAndAgeAsEmptyStrings(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{{
		Path:    "/Users/u/flocksight",
		Size:    14_000_000_000,
		Safety:  findings.Info,
		LastMod: testNow.AddDate(0, 0, -2), // recent → Age is ""
	}}}
	var buf bytes.Buffer
	if err := Encode(&buf, Build(res, testMeta())); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	row := firstFindingMap(t, buf.Bytes())

	for _, key := range []string{"rule_id", "age"} {
		v, ok := row[key]
		if !ok {
			t.Errorf("key %q missing; empty values are meaningful and must be emitted", key)
			continue
		}
		if v != "" {
			t.Errorf("%s = %v, want empty string", key, v)
		}
	}
}

func TestBuildOmitsZeroLastModified(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/unknown", Size: 100, Safety: findings.Info}, // LastMod zero
	}}
	r := Build(res, testMeta())
	if r.Findings[0].LastModified != nil {
		t.Errorf("LastModified = %v, want nil for zero LastMod", r.Findings[0].LastModified)
	}

	var buf bytes.Buffer
	if err := Encode(&buf, r); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(buf.String(), "0001") {
		t.Errorf("encoded report leaks year 0001:\n%s", buf.String())
	}
	if _, ok := firstFindingMap(t, buf.Bytes())["last_modified"]; ok {
		t.Errorf("last_modified present for zero LastMod:\n%s", buf.String())
	}
}

func TestBuildPreservesProtected(t *testing.T) {
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/Users/u/Documents/proj", Size: 100, Safety: findings.Info, Protected: true},
	}}
	r := Build(res, testMeta())
	if !r.Findings[0].Protected {
		t.Fatal("Protected = false, want true")
	}

	var buf bytes.Buffer
	if err := Encode(&buf, r); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if got := firstFindingMap(t, buf.Bytes())["protected"]; got != true {
		t.Errorf("protected = %v, want true", got)
	}
}

func TestBuildCopiesMeta(t *testing.T) {
	r := Build(scan.Result{}, testMeta())
	if r.ToolVersion != "dev" {
		t.Errorf("ToolVersion = %q, want %q", r.ToolVersion, "dev")
	}
	if !r.GeneratedAt.Equal(testNow) {
		t.Errorf("GeneratedAt = %v, want %v", r.GeneratedAt, testNow)
	}
	if r.ScannedPath != "/Users/u" {
		t.Errorf("ScannedPath = %q, want %q", r.ScannedPath, "/Users/u")
	}
	if r.MinSizeBytes != 500_000_000 {
		t.Errorf("MinSizeBytes = %d, want 500000000", r.MinSizeBytes)
	}
}

func TestEncodeRoundTrips(t *testing.T) {
	lastMod := testNow.AddDate(0, 0, -100)
	res := scan.Result{Findings: []findings.Finding{
		{RuleID: "r1", Category: "CI", Path: "/a", Size: 26_000_000_000, Items: 12,
			LastMod: lastMod, Safety: findings.Safe, What: "what", Cost: "cost"},
		{Path: "/b", Size: 5, Safety: findings.Info, Protected: true},
	}}
	want := Build(res, testMeta())

	var buf bytes.Buffer
	if err := Encode(&buf, want); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	var got Report
	dec := json.NewDecoder(&buf)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if dec.More() {
		t.Error("stdout carries more than one JSON document")
	}
	if !got.GeneratedAt.Equal(want.GeneratedAt) {
		t.Errorf("GeneratedAt = %v, want %v", got.GeneratedAt, want.GeneratedAt)
	}
	if got.Findings[0].LastModified == nil || !got.Findings[0].LastModified.Equal(lastMod) {
		t.Fatalf("LastModified did not survive: %v", got.Findings[0].LastModified)
	}
	// time.Time compares unequal across zone representations; normalize.
	got.GeneratedAt, want.GeneratedAt = time.Time{}, time.Time{}
	got.Findings[0].LastModified, want.Findings[0].LastModified = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip differs:\n got %+v\nwant %+v", got, want)
	}
}

func TestEncodeEndsWithNewline(t *testing.T) {
	var buf bytes.Buffer
	if err := Encode(&buf, Build(scan.Result{}, testMeta())); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Error("encoded report does not end in a newline")
	}
}

// firstFindingMap decodes the report and returns findings[0] as a raw map, so
// tests can assert on key presence rather than Go zero values.
func firstFindingMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var doc struct {
		Findings []map[string]any `json:"findings"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, b)
	}
	if len(doc.Findings) == 0 {
		t.Fatalf("report has no findings:\n%s", b)
	}
	return doc.Findings[0]
}

func TestBuildReportsUnreadableCount(t *testing.T) {
	// Sizes are a lower bound when directories could not be read, so the
	// document has to say so — a consumer cannot see the skipped dirs.
	res := scan.Result{
		Findings:   []findings.Finding{{Path: "/a", Size: 21_000_000, Safety: findings.Safe}},
		Unreadable: 3,
	}
	r := Build(res, testMeta())
	if r.Unreadable != 3 {
		t.Errorf("Unreadable = %d, want 3", r.Unreadable)
	}

	var buf bytes.Buffer
	if err := Encode(&buf, r); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got, ok := doc["unreadable"]; !ok || got != float64(3) {
		t.Errorf("unreadable = %v (present=%v), want 3", got, ok)
	}
}

func TestBuildEmitsUnreadableZero(t *testing.T) {
	// Always present: a missing key is ambiguous between "none" and "old tool".
	var buf bytes.Buffer
	if err := Encode(&buf, Build(scan.Result{}, testMeta())); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got, ok := doc["unreadable"]; !ok || got != float64(0) {
		t.Errorf("unreadable = %v (present=%v), want 0", got, ok)
	}
}
