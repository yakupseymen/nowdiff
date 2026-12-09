package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/yakupseymen/nowdiff/internal/config"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
)

func TestClampTreeWidth(t *testing.T) {
	m := &model{w: 120}
	if got := m.clampTreeWidth(4); got != 16 {
		t.Fatalf("min clamp = %d", got)
	}
	if got := m.clampTreeWidth(500); got != 100 {
		t.Fatalf("max clamp = %d", got)
	}
	if got := m.clampTreeWidth(40); got != 40 {
		t.Fatalf("in-range clamp = %d", got)
	}

	small := &model{w: 30}
	if got := small.clampTreeWidth(100); got > small.w-10 {
		t.Fatalf("small window clamp = %d", got)
	}
}

func TestDividerHitAndWidth(t *testing.T) {
	m := &model{w: 120, h: 30, treeW: 40}
	if got := m.treeInnerWidth(); got != 40 {
		t.Fatalf("treeInnerWidth = %d", got)
	}
	if got := m.previewPaneX(); got != 42 {
		t.Fatalf("previewPaneX = %d", got)
	}
	if got := m.dividerX(); got != 41 {
		t.Fatalf("dividerX = %d", got)
	}
	if !m.onDivider(41, 10) || !m.onDivider(42, 10) {
		t.Fatal("divider columns should be draggable")
	}
	if m.onDivider(40, 10) || m.onDivider(43, 10) {
		t.Fatal("non-divider columns should not be draggable")
	}
	if m.onDivider(41, 0) || m.onDivider(41, 29) {
		t.Fatal("header and footer should not be draggable")
	}

	auto := &model{w: 120}
	if got := auto.treeInnerWidth(); got != 45 {
		t.Fatalf("auto width = %d", got)
	}
	if auto.dividerX() == m.dividerX() {
		t.Fatal("auto and manual divider positions should differ")
	}
}

func TestDividerDragResizes(t *testing.T) {
	m := &model{w: 120, h: 30}
	if m.treeW != 0 {
		t.Fatal("manual width should start unset")
	}
	divider := m.dividerX()

	m.handleMouse(tea.MouseMsg{
		Type:   tea.MouseLeft,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      divider,
		Y:      10,
	})
	if !m.resizing {
		t.Fatal("press on divider should start resizing")
	}

	m.handleMouse(tea.MouseMsg{
		Type:   tea.MouseMotion,
		Action: tea.MouseActionMotion,
		Button: tea.MouseButtonLeft,
		X:      60,
		Y:      10,
	})
	if m.treeW != 59 {
		t.Fatalf("treeW after motion = %d, want 59", m.treeW)
	}
	if m.focus == focusPreview {
		t.Fatal("motion should not change focus")
	}
	if m.previewPaneX() == divider+1 {
		t.Fatal("preview should follow the new tree width")
	}

	m.handleMouse(tea.MouseMsg{
		Type:   tea.MouseRelease,
		Action: tea.MouseActionRelease,
		Button: tea.MouseButtonLeft,
		X:      60,
		Y:      10,
	})
	if m.resizing {
		t.Fatal("release should stop resizing")
	}
	if m.treeW != 59 {
		t.Fatalf("treeW after release = %d, want 59", m.treeW)
	}

	rightBorder := &model{w: 120, h: 30}
	rightBorder.handleMouse(tea.MouseMsg{
		Type:   tea.MouseLeft,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      rightBorder.dividerX() + 1,
		Y:      10,
	})
	rightBorder.handleMouse(tea.MouseMsg{
		Type:   tea.MouseMotion,
		Action: tea.MouseActionMotion,
		Button: tea.MouseButtonLeft,
		X:      60,
		Y:      10,
	})
	if rightBorder.treeW != 58 {
		t.Fatalf("right-border drag treeW = %d, want 58", rightBorder.treeW)
	}
}

func TestDividerDragIgnoredOverOverlay(t *testing.T) {
	m := &model{w: 120, h: 30, helpOpen: true}
	m.handleMouse(tea.MouseMsg{
		Type:   tea.MouseLeft,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      m.dividerX(),
		Y:      10,
	})
	if m.resizing {
		t.Fatal("overlay should block divider drag")
	}
	if m.treeW != 0 {
		t.Fatalf("treeW = %d, want auto", m.treeW)
	}
}

func TestRenderRowStripsTerminalEscapes(t *testing.T) {
	m := &model{collapsed: map[string]bool{}}
	file := m.renderRow(row{name: "evil\x1b]52;c;SGVsbG8=\x07.go"}, false, 80)
	dir := m.renderRow(row{name: "dir\x1b[2J", dir: true, path: "dir"}, false, 80)
	for _, line := range []string{file, dir} {
		if strings.ContainsRune(line, '\x1b') || strings.ContainsRune(line, '\x07') {
			t.Fatalf("row leaked a control character: %q", line)
		}
		if !strings.Contains(line, "·") {
			t.Fatalf("row should show sanitized name: %q", line)
		}
	}
}

func TestPreviewHeaderStripsTerminalEscapes(t *testing.T) {
	st := previewState{
		path: "evil\x1b]52;c;x\x07.go",
		change: &core.Change{
			Path:    "evil.go",
			OldPath: "old\x1b[2J.go",
			Status:  core.StatusRenamed,
		},
	}
	head := previewHeader(st)
	if strings.ContainsRune(head, '\x1b') || strings.ContainsRune(head, '\x07') {
		t.Fatalf("preview header leaked a control character: %q", head)
	}
}

func TestFooterClickOpensModal(t *testing.T) {
	newModel := func() *model {
		return &model{
			opts:     Options{Color: false},
			theme:    themeByName("default"),
			settings: config.Defaults(),
			st:       newStyles(false, themeByName("default")),
			view:     engine.View{},
			w:        120,
			h:        30,
		}
	}

	m := newModel()
	_ = m.renderFooter()
	var settingsHit, helpHit *footerHit
	for i := range m.footerHits {
		switch m.footerHits[i].action {
		case footerSettings:
			settingsHit = &m.footerHits[i]
		case footerHelp:
			helpHit = &m.footerHits[i]
		}
	}
	if settingsHit == nil || helpHit == nil {
		t.Fatalf("missing footer hits: %+v", m.footerHits)
	}

	m.handleMouse(tea.MouseMsg{Type: tea.MouseLeft, Button: tea.MouseButtonLeft, X: settingsHit.x0, Y: m.h - 1})
	if !m.settingsOpen {
		t.Fatal("settings should open from footer click")
	}

	m = newModel()
	_ = m.renderFooter()
	_ = m.renderFooter()
	for _, hit := range m.footerHits {
		if hit.action == footerHelp {
			m.handleMouse(tea.MouseMsg{Type: tea.MouseLeft, Button: tea.MouseButtonLeft, X: hit.x0, Y: m.h - 1})
		}
	}
	if !m.helpOpen {
		t.Fatal("help should open from footer click")
	}
}

func TestFooterClickIgnoresStatusRow(t *testing.T) {
	m := &model{
		opts:     Options{Color: false},
		theme:    themeByName("default"),
		settings: config.Defaults(),
		st:       newStyles(false, themeByName("default")),
		view:     engine.View{},
		w:        120,
		h:        30,
		status:   "saved",
	}
	_ = m.renderFooter()
	if len(m.footerHits) != 0 {
		t.Fatalf("status row should not have hits: %+v", m.footerHits)
	}
	m.handleMouse(tea.MouseMsg{Type: tea.MouseLeft, Button: tea.MouseButtonLeft, X: 60, Y: m.h - 1})
	if m.settingsOpen || m.helpOpen {
		t.Fatal("status row click should not open a modal")
	}
}

func TestOverlayModalDimsBackground(t *testing.T) {
	base := strings.Join([]string{
		"background line one",
		"background line two",
		"background line three",
		"background line four",
		"background line five",
	}, "\n")
	box := "BOX"
	out := overlayModal(base, box, 40, 5)
	if !strings.Contains(out, box) {
		t.Fatalf("overlay missing box:\n%s", out)
	}
	if !strings.Contains(out, "background") {
		t.Fatalf("overlay lost background:\n%s", out)
	}
	if !strings.Contains(out, "\x1b[2m") {
		t.Fatalf("overlay should dim background:\n%q", out)
	}
	if got := len(strings.Split(out, "\n")); got != 5 {
		t.Fatalf("overlay height = %d", got)
	}
}

func TestFooterStatsStayVisible(t *testing.T) {
	m := &model{
		opts:     Options{Color: false},
		theme:    themeByName("default"),
		settings: config.Defaults(),
		st:       newStyles(false, themeByName("default")),
		w:        80,
		h:        24,
		view: engine.View{
			Stats: core.Stats{Modified: 2, Added: 1, Deleted: 0, Renamed: 3, LinesAdded: 2922, LinesDeleted: 178},
		},
	}
	stats, width := m.footerStats()
	if ansi.StringWidth(stats) != width {
		t.Fatalf("stats width = %d, actual %d", width, ansi.StringWidth(stats))
	}
	if !strings.Contains(stats, "+2922") || !strings.Contains(stats, "-178") {
		t.Fatalf("stats missing line counts: %q", stats)
	}

	out := m.renderFooter()
	for _, want := range []string{"[s] settings", "[?] help", "+2922", "-178", "M2", "R3"} {
		if !strings.Contains(out, want) {
			t.Fatalf("footer missing %q at width %d:\n%s", want, m.w, out)
		}
	}
	if len(m.footerHits) != 2 {
		t.Fatalf("footer hits = %+v", m.footerHits)
	}
}
