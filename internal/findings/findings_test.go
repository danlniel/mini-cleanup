package findings

import (
	"testing"
	"time"
)

func TestHumanSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{999, "999 B"},
		{1500, "1.5 KB"},
		{532_400_000, "532.4 MB"},
		{11_000_000_000, "11.0 GB"},
		{2_300_000_000_000, "2.3 TB"},
	}
	for _, c := range cases {
		if got := HumanSize(c.in); got != c.want {
			t.Errorf("HumanSize(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		last time.Time
		want string
	}{
		{time.Time{}, ""},
		{now.AddDate(0, 0, -5), ""},
		{now.AddDate(0, 0, -45), "untouched for 45 days"},
		{now.AddDate(0, 0, -240), "untouched for 8 months"},
		{now.AddDate(0, 0, -800), "untouched for 2 years"},
	}
	for _, c := range cases {
		if got := Age(c.last, now); got != c.want {
			t.Errorf("Age(%v) = %q, want %q", c.last, got, c.want)
		}
	}
}

func TestGroupAndSort(t *testing.T) {
	fs := []Finding{
		{Path: "/a", Size: 10, Safety: Review},
		{Path: "/b", Size: 30, Safety: Safe},
		{Path: "/c", Size: 20, Safety: Safe},
	}
	gs := GroupAndSort(fs)
	if len(gs) != 2 {
		t.Fatalf("got %d groups, want 2 (empty Info group omitted)", len(gs))
	}
	if gs[0].Safety != Safe || gs[1].Safety != Review {
		t.Fatalf("group order wrong: %v, %v", gs[0].Safety, gs[1].Safety)
	}
	if gs[0].Findings[0].Path != "/b" || gs[0].Findings[1].Path != "/c" {
		t.Errorf("Safe group not size-desc: %+v", gs[0].Findings)
	}
	if gs[0].Total != 50 {
		t.Errorf("Safe group Total = %d, want 50", gs[0].Total)
	}
	if TotalSize(fs) != 60 {
		t.Errorf("TotalSize = %d, want 60", TotalSize(fs))
	}
}
