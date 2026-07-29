// Package tui renders mini-cleanup's four screens with Bubble Tea.
package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/danlniel/mini-cleanup/internal/clean"
	"github.com/danlniel/mini-cleanup/internal/findings"
	"github.com/danlniel/mini-cleanup/internal/scan"
)

// Messages produced by the wiring in cmd (or by test stubs).
type (
	ProgressMsg  scan.Progress
	ScanDoneMsg  scan.Result
	CleanDoneMsg []clean.ItemResult
)

type screen int

const (
	screenScan screen = iota
	screenFindings
	screenConfirm
	screenClean
	screenDone
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	safeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	reviewStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	infoStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
)

type row struct {
	header bool
	title  string
	f      findings.Finding
}

// Model is the Bubble Tea model for the whole app.
type Model struct {
	screen    screen
	poll      func() tea.Msg
	runClean  func([]findings.Finding) tea.Cmd
	permanent bool

	progress scan.Progress
	result   scan.Result
	groups   []findings.Group

	rows      []row
	cursor    int
	selected  map[string]bool
	filter    string
	filtering bool
	detail    bool
	help      bool
	armed     bool // permanent mode: first y pressed, awaiting second

	results       []clean.ItemResult
	width, height int
}

// New builds the model. poll/runClean are injected by cmd (stubs in tests).
func New(poll func() tea.Msg, runClean func([]findings.Finding) tea.Cmd, permanent bool) Model {
	return Model{poll: poll, runClean: runClean, permanent: permanent, selected: map[string]bool{}}
}

func (m Model) Init() tea.Cmd { return m.pollCmd() }

func (m Model) pollCmd() tea.Cmd {
	if m.poll == nil {
		return nil
	}
	p := m.poll
	return func() tea.Msg { return p() }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case ProgressMsg:
		m.progress = scan.Progress(msg)
		return m, m.pollCmd()
	case ScanDoneMsg:
		m.result = scan.Result(msg)
		m.groups = findings.GroupAndSort(m.result.Findings)
		m.screen = screenFindings
		m.rebuild()
		return m, nil
	case CleanDoneMsg:
		m.results = msg
		m.screen = screenDone
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.screen {
	case screenScan, screenClean:
		if k == "q" {
			return m, tea.Quit
		}
	case screenDone:
		if k == "q" || k == "enter" {
			return m, tea.Quit
		}
	case screenConfirm:
		switch k {
		case "y":
			if m.permanent && !m.armed {
				m.armed = true // extra confirmation step for permanent mode (spec §7)
				return m, nil
			}
			m.screen = screenClean
			return m, m.runClean(m.selectedFindings())
		case "esc", "n", "q":
			m.armed = false
			m.screen = screenFindings
		}
	case screenFindings:
		return m.handleFindingsKey(k, msg)
	}
	return m, nil
}

func (m Model) handleFindingsKey(k string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch k {
		case "esc":
			m.filter, m.filtering = "", false
		case "enter":
			m.filtering = false
		case "backspace":
			if len(m.filter) > 0 {
				m.filter = m.filter[:len(m.filter)-1]
			}
		default:
			if msg.Type == tea.KeyRunes {
				m.filter += string(msg.Runes)
			}
		}
		m.rebuild()
		return m, nil
	}
	if m.detail {
		m.detail = false
		return m, nil
	}
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.help = !m.help
	case "j", "down":
		m.cursor = m.nextRow(m.cursor, +1)
	case "k", "up":
		m.cursor = m.nextRow(m.cursor, -1)
	case " ":
		if len(m.rows) == 0 {
			break
		}
		r := m.rows[m.cursor]
		if !r.header && !r.f.Protected {
			if m.selected[r.f.Path] {
				delete(m.selected, r.f.Path)
			} else {
				m.selected[r.f.Path] = true
			}
		}
	case "a":
		for _, g := range m.groups {
			if g.Safety != findings.Safe {
				continue
			}
			for _, f := range g.Findings {
				if !f.Protected {
					m.selected[f.Path] = true
				}
			}
		}
	case "enter":
		if len(m.rows) > 0 && !m.rows[m.cursor].header {
			m.detail = true
		}
	case "/":
		m.filtering = true
		m.filter = ""
	case "c":
		if len(m.selected) > 0 {
			m.screen = screenConfirm
		}
	}
	return m, nil
}

// rebuild regenerates rows from groups + filter and clamps the cursor.
func (m *Model) rebuild() {
	m.rows = m.rows[:0]
	for _, g := range m.groups {
		var section []row
		for _, f := range g.Findings {
			if m.filter != "" && !strings.Contains(strings.ToLower(f.Path), strings.ToLower(m.filter)) {
				continue
			}
			section = append(section, row{f: f})
		}
		if len(section) == 0 {
			continue
		}
		m.rows = append(m.rows, row{header: true, title: sectionTitle(g)})
		m.rows = append(m.rows, section...)
	}
	m.cursor = m.nextRow(-1, +1)
}

func sectionTitle(g findings.Group) string {
	switch g.Safety {
	case findings.Safe:
		return fmt.Sprintf("SAFE — regenerates automatically (%s)", findings.HumanSize(g.Total))
	case findings.Review:
		return fmt.Sprintf("REVIEW — safe but has a cost (%s)", findings.HumanSize(g.Total))
	default:
		return fmt.Sprintf("LARGE / UNRECOGNIZED — informational (%s)", findings.HumanSize(g.Total))
	}
}

// nextRow returns the nearest non-header row from i in direction d.
func (m Model) nextRow(i, d int) int {
	for j := i + d; j >= 0 && j < len(m.rows); j += d {
		if !m.rows[j].header {
			return j
		}
	}
	if i >= 0 && i < len(m.rows) {
		return i
	}
	return 0
}

func (m Model) selectedFindings() []findings.Finding {
	var out []findings.Finding
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if m.selected[f.Path] {
				out = append(out, f)
			}
		}
	}
	return out
}

func (m Model) selectedTotal() int64 {
	var t int64
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if m.selected[f.Path] {
				t += f.Size
			}
		}
	}
	return t
}

func (m Model) View() string {
	switch m.screen {
	case screenScan:
		return boxStyle.Render(fmt.Sprintf(
			"%s\n\nfiles seen  %d\nmapped      %s\n\n%s",
			titleStyle.Render("mini-cleanup — scanning…"),
			m.progress.Files, findings.HumanSize(m.progress.Bytes),
			dimStyle.Render(truncate(m.progress.Current, 60)),
		))
	case screenFindings:
		return m.viewFindings()
	case screenConfirm:
		return m.viewConfirm()
	case screenClean:
		return boxStyle.Render("cleaning…")
	case screenDone:
		return m.viewDone()
	}
	return ""
}

func (m Model) viewFindings() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("mini-cleanup") + "\n\n")
	if m.detail {
		return m.viewDetail()
	}
	if m.help {
		return boxStyle.Render(
			"j/k move · space select · a all safe · enter details\n" +
				"/ filter · c clean selected · ? close help · q quit")
	}
	now := time.Now()
	var maxSize int64
	for _, g := range m.groups {
		for _, f := range g.Findings {
			if f.Size > maxSize {
				maxSize = f.Size
			}
		}
	}
	for i, r := range m.rows {
		if r.header {
			b.WriteString("\n" + titleStyle.Render(r.title) + "\n")
			continue
		}
		mark := "[ ]"
		if m.selected[r.f.Path] {
			mark = "[x]"
		}
		if r.f.Protected {
			mark = " ✕ "
		}
		style := safeStyle
		switch r.f.Safety {
		case findings.Review:
			style = reviewStyle
		case findings.Info:
			style = infoStyle
		}
		line := fmt.Sprintf("%s %-46s %s %10s  %s",
			mark, truncate(displayPath(r.f.Path), 46), sizeBar(r.f.Size, maxSize),
			findings.HumanSize(r.f.Size), dimStyle.Render(findings.Age(r.f.LastMod, now)))
		if i == m.cursor {
			line = cursorStyle.Render(line)
		} else {
			line = style.Render(line)
		}
		b.WriteString(line + "\n")
	}
	filterNote := ""
	if m.filter != "" || m.filtering {
		filterNote = fmt.Sprintf(" · filter: %q", m.filter)
	}
	unreadable := ""
	if m.result.Unreadable > 0 {
		unreadable = dimStyle.Render(fmt.Sprintf(
			"\n%d locations unreadable — grant Terminal Full Disk Access to include them", m.result.Unreadable))
	}
	var reclaimable int64
	for _, g := range m.groups {
		if g.Safety != findings.Info {
			reclaimable += g.Total
		}
	}
	b.WriteString(fmt.Sprintf("\nscanned %s · reclaimable %s · %s selected%s%s\n%s",
		findings.HumanSize(m.result.TotalBytes), findings.HumanSize(reclaimable),
		titleStyle.Render(findings.HumanSize(m.selectedTotal())), filterNote, unreadable,
		dimStyle.Render("space select · a all safe · enter details · / filter · c clean · ? help · q quit")))
	return b.String()
}

func (m Model) viewDetail() string {
	f := m.rows[m.cursor].f
	prot := ""
	if f.Protected {
		prot = warnStyle.Render("\nPROTECTED — delete manually if you really want this gone")
	}
	return boxStyle.Render(fmt.Sprintf(
		"%s\n\npath   %s\nsize   %s (%d items)\nage    %s\nlevel  %s\n\nwhat   %s\ncost   %s%s\n\n%s",
		titleStyle.Render(displayPath(f.Path)), f.Path,
		findings.HumanSize(f.Size), f.Items,
		orDash(findings.Age(f.LastMod, time.Now())), f.Safety.String(),
		f.What, f.Cost, prot,
		dimStyle.Render("any key to close")))
}

func (m Model) viewConfirm() string {
	sel := m.selectedFindings()
	var b strings.Builder
	b.WriteString(titleStyle.Render("About to remove:") + "\n\n")
	max := 15
	for i, f := range sel {
		if i == max {
			b.WriteString(dimStyle.Render(fmt.Sprintf("… and %d more\n", len(sel)-max)))
			break
		}
		b.WriteString(fmt.Sprintf("  %s  %s\n", findings.HumanSize(f.Size), f.Path))
	}
	dest := safeStyle.Render("→ Move to Trash (restorable until you empty it)")
	if m.permanent {
		dest = warnStyle.Render("→ PERMANENT DELETE — cannot be undone")
		if m.armed {
			dest += warnStyle.Render("\n→ press y again to really delete")
		}
	}
	// The trash finding is always a permanent empty regardless of mode — repeat
	// the warning whenever it is part of the selection (spec §4).
	for _, f := range sel {
		if f.RuleID == "trash" {
			dest += warnStyle.Render("\n→ ~/.Trash will be emptied PERMANENTLY — this cannot be undone")
			break
		}
	}
	b.WriteString(fmt.Sprintf("\n%s\n%s\n\n%s",
		titleStyle.Render(findings.HumanSize(m.selectedTotal())+" total"), dest,
		dimStyle.Render("y confirm · esc back")))
	return boxStyle.Render(b.String())
}

func (m Model) viewDone() string {
	var freed int64
	var fails []clean.ItemResult
	for _, r := range m.results {
		if r.Err != nil {
			fails = append(fails, r)
		} else {
			freed += r.Freed
		}
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render(fmt.Sprintf("Freed %s", findings.HumanSize(freed))) + "\n")
	if !m.permanent {
		b.WriteString(dimStyle.Render("items are in Trash until you empty it\n"))
	}
	for _, f := range fails {
		b.WriteString(warnStyle.Render(fmt.Sprintf("failed: %s — %v\n", f.Path, f.Err)))
	}
	b.WriteString("\n" + dimStyle.Render("q quit"))
	return boxStyle.Render(b.String())
}

func displayPath(p string) string { return p }

// sizeBar renders an 8-cell bar proportional to the largest finding.
func sizeBar(size, max int64) string {
	if max <= 0 {
		return strings.Repeat("░", 8)
	}
	n := int(size * 8 / max)
	if n < 1 {
		n = 1
	}
	return strings.Repeat("█", n) + strings.Repeat("░", 8-n)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n+1:]
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
