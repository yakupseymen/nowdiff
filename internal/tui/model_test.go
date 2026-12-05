package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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
