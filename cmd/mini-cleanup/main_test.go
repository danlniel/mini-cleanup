package main

import (
	"testing"

	"github.com/danlniel/mini-cleanup/internal/findings"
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
