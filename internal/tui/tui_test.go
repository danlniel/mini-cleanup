package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/scan"
)

func fixtureModel() Model {
	m := New(nil, func(fs []findings.Finding) tea.Cmd {
		return func() tea.Msg { return CleanDoneMsg{{Path: "/x", Freed: 100}} }
	}, false)
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/dd", Size: 300, Safety: findings.Safe, RuleID: "xcode-deriveddata"},
		{Path: "/nm", Size: 200, Safety: findings.Safe, RuleID: "node-modules"},
		{Path: "/sim", Size: 500, Safety: findings.Review, RuleID: "simulator-devices"},
		{Path: "/big", Size: 400, Safety: findings.Info, Protected: true},
	}}
	nm, _ := m.Update(ScanDoneMsg(res))
	return nm.(Model)
}

func key(s string) tea.KeyMsg {
	switch s {
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func press(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	return m
}

func TestScanDoneBuildsFindingsScreen(t *testing.T) {
	m := fixtureModel()
	if m.screen != screenFindings {
		t.Fatalf("screen = %v, want findings", m.screen)
	}
	// 3 groups (Safe, Review, Info) -> 3 headers + 4 finding rows
	if len(m.rows) != 7 {
		t.Fatalf("rows = %d, want 7", len(m.rows))
	}
	if m.rows[m.cursor].header {
		t.Error("cursor must start on a finding row, not a header")
	}
}

func TestNavigationSkipsHeaders(t *testing.T) {
	m := fixtureModel()
	start := m.cursor
	m = press(t, m, "j")
	if m.rows[m.cursor].header || m.cursor == start {
		t.Errorf("j landed wrong: cursor %d (header=%v)", m.cursor, m.rows[m.cursor].header)
	}
	m = press(t, m, "k")
	if m.cursor != start {
		t.Errorf("k must return to %d, got %d", start, m.cursor)
	}
}

func TestSelectionRules(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, " ") // first Safe row (/dd, largest first -> /dd 300? sorted desc: dd 300, nm 200)
	if !m.selected["/dd"] {
		t.Error("space must select the Safe row under cursor")
	}
	// jump to protected Info row: j j j (nm, sim, big)
	m = press(t, m, "j", "j", "j", " ")
	if m.selected["/big"] {
		t.Error("protected Info row must not be selectable")
	}
	m = press(t, m, "a")
	if !m.selected["/dd"] || !m.selected["/nm"] {
		t.Error("a must select all Safe rows")
	}
	if m.selected["/sim"] {
		t.Error("a must not select Review rows")
	}
}

func TestConfirmCleanFlow(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, "c")
	if m.screen != screenFindings {
		t.Fatal("c with empty selection must stay on findings")
	}
	m = press(t, m, " ", "c")
	if m.screen != screenConfirm {
		t.Fatalf("screen = %v, want confirm", m.screen)
	}
	m = press(t, m, "esc")
	if m.screen != screenFindings {
		t.Fatal("esc must go back to findings")
	}
	m = press(t, m, "c")
	nm, cmd := m.Update(key("y"))
	m = nm.(Model)
	if m.screen != screenClean || cmd == nil {
		t.Fatalf("y must enter cleaning with a cmd, screen=%v", m.screen)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if m.screen != screenDone {
		t.Fatalf("CleanDoneMsg must reach done, screen=%v", m.screen)
	}
}

func TestPermanentDoubleConfirm(t *testing.T) {
	m := fixtureModel()
	m.permanent = true
	m = press(t, m, " ", "c", "y")
	if m.screen != screenConfirm || !m.armed {
		t.Fatalf("first y in permanent mode must arm, screen=%v armed=%v", m.screen, m.armed)
	}
	nm, cmd := m.Update(key("y"))
	m = nm.(Model)
	if m.screen != screenClean || cmd == nil {
		t.Fatal("second y must execute")
	}
}

func TestConfirmWarnsOnTrashEmpty(t *testing.T) {
	m := New(nil, func(fs []findings.Finding) tea.Cmd { return nil }, false)
	res := scan.Result{Findings: []findings.Finding{
		{Path: "/Users/u/.Trash", Size: 100, Safety: findings.Review, RuleID: "trash"},
	}}
	nm, _ := m.Update(ScanDoneMsg(res))
	m = nm.(Model)
	m = press(t, m, " ", "c")
	if m.screen != screenConfirm {
		t.Fatalf("expected confirm screen, got %v", m.screen)
	}
	view := m.View()
	if !strings.Contains(view, "PERMANENTLY") {
		t.Errorf("confirm view must warn about permanent trash empty; got:\n%s", view)
	}
}

func TestFilter(t *testing.T) {
	m := fixtureModel()
	m = press(t, m, "/", "s", "i", "m", "enter")
	count := 0
	for _, r := range m.rows {
		if !r.header {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("filter 'sim' must leave 1 finding row, got %d", count)
	}
}
