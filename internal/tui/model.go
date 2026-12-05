package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/yakupseymen/nowdiff/internal/clipboard"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/imageproto"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

// Options controls the interactive UI.
type Options struct {
	All   bool
	Color bool
}

type focusPane int

const (
	focusTree focusPane = iota
	focusPreview
)

type model struct {
	sess *engine.Session
	opts Options
	st   styles

	w, h int
	view engine.View

	treeW     int
	resizing  bool
	resizeOff int

	all         bool
	allPaths    []string
	allPathsAt  time.Time
	collapsed   map[string]bool
	sortMode    int
	filter      string
	filtering   bool
	filterInput textinput.Model
	filterSaved string

	rows       []row
	sel        int
	selPath    string
	treeScroll int
	follow     bool
	focus      focusPane

	mode          previewMode
	preview       previewState
	previewGen    int
	previewKey    string
	previewOffset int
	previewTotal  int

	helpOpen     bool
	logOpen      bool
	logOffset    int
	confirmReset bool

	status   string
	statusAt time.Time
}

type sessionMsg struct{}
type tickMsg time.Time
type resetMsg struct{ err error }
type copiedMsg struct{ err error }

func Run(ctx context.Context, sess *engine.Session, opts Options) error {
	ti := textinput.New()
	ti.Placeholder = "filter…"
	ti.CharLimit = 200
	m := &model{
		sess:        sess,
		opts:        opts,
		st:          newStyles(opts.Color),
		all:         opts.All,
		collapsed:   make(map[string]bool),
		filterInput: ti,
		previewKey:  "init",
		mode:        modeDiff,
	}
	p := tea.NewProgram(m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithContext(ctx),
	)
	_, err := p.Run()
	return err
}

func (m *model) Init() tea.Cmd {
	m.view = m.sess.View()
	m.refreshPaths(true)
	m.rebuildRows()
	m.syncSelection(false)
	cmd := m.ensurePreview()
	return tea.Batch(cmd, waitForSession(m.sess), tickCmd())
}

func waitForSession(sess *engine.Session) tea.Cmd {
	return func() tea.Msg {
		<-sess.Updates()
		return sessionMsg{}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.clampScroll()
		return m, m.ensurePreview()

	case sessionMsg:
		m.view = m.sess.View()
		m.refreshPaths(false)
		before := m.selectedPath()
		m.rebuildRows()
		m.syncSelection(m.follow)
		cmd := m.ensurePreview()
		if before != m.selectedPath() {
			m.previewOffset = 0
		}
		return m, tea.Batch(cmd, waitForSession(m.sess))

	case tickMsg:
		m.view = m.sess.View()
		if m.status != "" && time.Since(m.statusAt) > 3*time.Second {
			m.status = ""
		}
		m.rebuildRows()
		m.syncSelection(m.follow)
		return m, tickCmd()

	case previewMsg:
		if msg.gen != m.previewGen {
			return m, nil
		}
		m.preview = msg.state
		m.previewTotal = 0
		return m, nil

	case resetMsg:
		m.confirmReset = false
		if msg.err != nil {
			m.setStatus("reset failed: " + msg.err.Error())
		} else {
			m.setStatus("baseline reset")
			m.view = m.sess.View()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		return m, nil

	case copiedMsg:
		if msg.err != nil {
			m.setStatus("copy failed: " + msg.err.Error())
		} else {
			m.setStatus("path copied")
		}
		return m, nil

	case tea.MouseMsg:
		return m, m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.confirmReset {
		switch key {
		case "y", "Y", "enter":
			return m, resetCmd(m.sess)
		case "n", "N", "esc", "q":
			m.confirmReset = false
		}
		return m, nil
	}
	if m.helpOpen {
		switch key {
		case "esc", "?", "q", "enter":
			m.helpOpen = false
		}
		return m, nil
	}
	if m.logOpen {
		switch key {
		case "esc", "l", "q":
			m.logOpen = false
		case "j", "down":
			m.logOffset++
		case "k", "up":
			if m.logOffset > 0 {
				m.logOffset--
			}
		case "g", "home":
			m.logOffset = 0
		case "G", "end":
			m.logOffset = len(m.view.Events)
		}
		return m, nil
	}
	if m.filtering {
		switch key {
		case "enter":
			m.filtering = false
			m.filter = m.filterInput.Value()
			m.filterInput.Blur()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		case "esc":
			m.filtering = false
			m.filter = m.filterSaved
			m.filterInput.Blur()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.filter = m.filterInput.Value()
		m.rebuildRows()
		m.syncSelection(false)
		return m, tea.Batch(cmd, m.ensurePreview())
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "?", "F1":
		m.helpOpen = true
		return m, nil

	case "j", "down":
		if m.focus == focusPreview {
			m.scrollPreview(1)
			return m, nil
		}
		m.moveSelection(1)
		return m, m.ensurePreview()
	case "k", "up":
		if m.focus == focusPreview {
			m.scrollPreview(-1)
			return m, nil
		}
		m.moveSelection(-1)
		return m, m.ensurePreview()
	case "g", "home":
		m.sel = 0
		m.syncSelectedPath()
		return m, m.ensurePreview()
	case "G", "end":
		if len(m.rows) > 0 {
			m.sel = len(m.rows) - 1
			m.syncSelectedPath()
		}
		return m, m.ensurePreview()
	case "ctrl+d", "pgdown":
		if m.focus == focusPreview {
			m.scrollPreview(m.previewPage())
			return m, nil
		}
		m.moveSelection(m.previewPage())
		return m, m.ensurePreview()
	case "ctrl+u", "pgup":
		if m.focus == focusPreview {
			m.scrollPreview(-m.previewPage())
			return m, nil
		}
		m.moveSelection(-m.previewPage())
		return m, m.ensurePreview()

	case "enter", " ", "right":
		r := m.selectedRow()
		if r == nil {
			return m, nil
		}
		if r.dir {
			if key == "right" {
				delete(m.collapsed, r.path)
			} else {
				m.collapsed[r.path] = !m.collapsed[r.path]
			}
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		if key == "right" || key == "enter" {
			m.focus = focusPreview
		}
		return m, m.ensurePreview()

	case "left", "h":
		if m.focus == focusPreview {
			m.focus = focusTree
			return m, nil
		}
		r := m.selectedRow()
		if r == nil {
			return m, nil
		}
		if r.dir && !m.collapsed[r.path] {
			m.collapsed[r.path] = true
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		parent := parentPath(r.path)
		if parent == "" {
			return m, nil
		}
		for i := len(m.rows) - 1; i >= 0; i-- {
			if m.rows[i].path == parent {
				m.sel = i
				m.syncSelectedPath()
				break
			}
		}
		return m, m.ensurePreview()

	case "tab":
		if m.focus == focusTree {
			m.focus = focusPreview
		} else {
			m.focus = focusTree
		}
		return m, nil

	case "f":
		m.follow = !m.follow
		if m.follow {
			m.selectMostRecent()
		}
		m.setStatus(fmt.Sprintf("follow %s", onOff(m.follow)))
		return m, m.ensurePreview()
	case "a":
		m.all = !m.all
		m.refreshPaths(true)
		m.rebuildRows()
		m.syncSelection(false)
		m.setStatus(fmt.Sprintf("show all files %s", onOff(m.all)))
		return m, m.ensurePreview()
	case "t":
		m.sortMode = (m.sortMode + 1) % 3
		m.rebuildRows()
		m.syncSelection(false)
		m.setStatus("sort: " + sortName(m.sortMode))
		return m, m.ensurePreview()
	case "d":
		if m.mode == modeFull {
			m.mode = modeDiff
		} else if m.mode == modeDiff {
			m.mode = modeSide
		} else {
			m.mode = modeDiff
		}
		m.previewOffset = 0
		m.setStatus("view: " + modeName(m.mode))
		return m, m.ensurePreview()
	case "p":
		if m.mode == modeFull {
			m.mode = modeDiff
		} else {
			m.mode = modeFull
		}
		m.previewOffset = 0
		m.setStatus("view: " + modeName(m.mode))
		return m, m.ensurePreview()
	case "r":
		if m.sess.GitMode() {
			m.setStatus("baseline is git HEAD; reset unavailable")
			return m, nil
		}
		m.confirmReset = true
		return m, nil
	case "l":
		m.logOpen = true
		m.logOffset = 0
		return m, nil
	case "/":
		m.filtering = true
		m.filterSaved = m.filter
		m.filterInput.SetValue(m.filter)
		m.filterInput.CursorEnd()
		m.filterInput.Focus()
		return m, textinput.Blink
	case "y":
		p := m.selectedPath()
		if p == "" {
			return m, nil
		}
		return m, copyCmd(p)
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.filterInput.SetValue("")
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		return m, nil
	}
	return m, nil
}

func (m *model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.helpOpen || m.logOpen || m.confirmReset {
		return nil
	}

	// Drag the divider between the tree and the preview to resize the sidebar.
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.onDivider(msg.X, msg.Y) {
		m.resizing = true
		m.resizeOff = msg.X - m.dividerX()
		return nil
	}
	if m.resizing {
		switch {
		case msg.Action == tea.MouseActionMotion || msg.Type == tea.MouseMotion:
			m.treeW = m.clampTreeWidth(msg.X - 1 - m.resizeOff)
		case msg.Action == tea.MouseActionRelease || msg.Type == tea.MouseRelease:
			m.resizing = false
			m.resizeOff = 0
			return m.ensurePreview()
		}
		return nil
	}

	switch msg.Type {
	case tea.MouseWheelUp:
		if m.previewPaneX() <= msg.X {
			m.scrollPreview(-3)
		} else {
			m.moveSelection(-3)
		}
		return m.ensurePreview()
	case tea.MouseWheelDown:
		if m.previewPaneX() <= msg.X {
			m.scrollPreview(3)
		} else {
			m.moveSelection(3)
		}
		return m.ensurePreview()
	case tea.MouseLeft:
		if msg.Y < 1 || m.h <= 0 {
			return nil
		}
		if msg.X < m.previewPaneX() {
			idx := m.treeScroll + (msg.Y - 2)
			if idx >= 0 && idx < len(m.rows) {
				m.sel = idx
				m.syncSelectedPath()
				m.focus = focusTree
				if m.rows[idx].dir {
					m.collapsed[m.rows[idx].path] = !m.collapsed[m.rows[idx].path]
					m.rebuildRows()
					m.syncSelection(false)
				}
				return m.ensurePreview()
			}
		} else {
			m.focus = focusPreview
		}
	}
	return nil
}

func resetCmd(sess *engine.Session) tea.Cmd {
	return func() tea.Msg {
		return resetMsg{err: sess.Reset(context.Background())}
	}
}

func copyCmd(path string) tea.Cmd {
	return func() tea.Msg {
		return copiedMsg{err: clipboard.Copy(path)}
	}
}

func (m *model) selectMostRecent() {
	best := -1
	var latest time.Time
	for i, r := range m.rows {
		if r.dir || r.change == nil {
			continue
		}
		if best == -1 || r.change.LastChanged.After(latest) {
			best = i
			latest = r.change.LastChanged
		}
	}
	if best >= 0 {
		m.sel = best
		m.syncSelectedPath()
	}
}

func (m *model) refreshPaths(force bool) {
	if !m.all {
		m.allPaths = nil
		return
	}
	if !force && time.Since(m.allPathsAt) < 2*time.Second {
		return
	}
	m.allPaths = m.sess.AllPaths()
	m.allPathsAt = time.Now()
}

func (m *model) rebuildRows() {
	tree := buildTree(m.view.Changes, m.allPaths, m.all)
	m.rows = flattenTree(tree, m.collapsed, m.filter, m.sortMode)
}

func (m *model) syncSelection(follow bool) {
	if len(m.rows) == 0 {
		m.sel = -1
		m.selPath = ""
		return
	}
	if follow {
		m.selectMostRecent()
	}
	if m.selPath != "" {
		for i, r := range m.rows {
			if r.path == m.selPath {
				m.sel = i
				m.ensureTreeVisible()
				return
			}
		}
	}
	if m.sel < 0 || m.sel >= len(m.rows) {
		m.sel = 0
	}
	m.syncSelectedPath()
	m.ensureTreeVisible()
}

func (m *model) syncSelectedPath() {
	if m.sel >= 0 && m.sel < len(m.rows) {
		m.selPath = m.rows[m.sel].path
		m.ensureTreeVisible()
	}
}

func (m *model) moveSelection(delta int) {
	if len(m.rows) == 0 {
		return
	}
	m.sel += delta
	if m.sel < 0 {
		m.sel = 0
	}
	if m.sel >= len(m.rows) {
		m.sel = len(m.rows) - 1
	}
	m.syncSelectedPath()
}

func (m *model) selectedRow() *row {
	if m.sel < 0 || m.sel >= len(m.rows) {
		return nil
	}
	r := m.rows[m.sel]
	return &r
}

func (m *model) selectedPath() string {
	if r := m.selectedRow(); r != nil {
		return r.path
	}
	return ""
}

func (m *model) selectedChange() *core.Change {
	if r := m.selectedRow(); r != nil {
		return r.change
	}
	return nil
}

func (m *model) ensurePreview() tea.Cmd {
	path := m.selectedPath()
	c := m.selectedChange()
	width := m.previewContentWidth()
	height := m.treeInnerHeight()
	key := previewKey(path, c, m.mode, width, height, m.opts.Color)
	if key == m.previewKey {
		return nil
	}
	m.previewKey = key
	m.previewGen++
	m.previewOffset = 0
	m.previewTotal = 0
	gen := m.previewGen
	return loadPreview(m.sess, path, c, m.mode, gen, width, height, m.opts.Color)
}

func (m *model) previewContentWidth() int {
	w := m.w - m.previewPaneX() - 2
	if w < 8 {
		w = 8
	}
	return w
}

func (m *model) scrollPreview(delta int) {
	m.previewOffset += delta
	if m.previewOffset < 0 {
		m.previewOffset = 0
	}
	max := m.previewTotal
	if max > 0 {
		max -= m.previewBodyHeight()
		if max < 0 {
			max = 0
		}
		if m.previewOffset > max {
			m.previewOffset = max
		}
	}
}

func (m *model) previewPage() int {
	h := m.previewBodyHeight()
	if h < 2 {
		return 1
	}
	return h - 1
}

func (m *model) previewBodyHeight() int {
	h := m.h - 5
	if h < 1 {
		h = 1
	}
	return h
}

func (m *model) treeInnerHeight() int {
	h := m.h - 4
	if h < 1 {
		h = 1
	}
	return h
}

func (m *model) treeInnerWidth() int {
	if m.treeW > 0 {
		return m.clampTreeWidth(m.treeW)
	}
	w := m.w * 38 / 100
	if w < 24 {
		w = 24
	}
	if w > 64 {
		w = 64
	}
	if m.w > 0 && w > m.w-20 {
		w = m.w - 20
	}
	if w < 10 {
		w = 10
	}
	return w
}

func (m *model) clampTreeWidth(w int) int {
	if m.w <= 0 {
		return w
	}
	minW := 16
	maxW := m.w - 20
	if maxW < minW {
		maxW = m.w - 10
	}
	if maxW < 8 {
		maxW = 8
	}
	if w < minW {
		w = minW
	}
	if w > maxW {
		w = maxW
	}
	if w < 8 {
		w = 8
	}
	return w
}

func (m *model) dividerX() int {
	return m.previewPaneX() - 1
}

func (m *model) onDivider(x, y int) bool {
	if y < 1 || y >= m.h-1 {
		return false
	}
	d := m.dividerX()
	return x == d || x == d+1
}

func (m *model) previewPaneX() int {
	return m.treeInnerWidth() + 2
}

func (m *model) ensureTreeVisible() {
	h := m.treeInnerHeight()
	if m.sel < m.treeScroll {
		m.treeScroll = m.sel
	}
	if m.sel >= m.treeScroll+h {
		m.treeScroll = m.sel - h + 1
	}
	if m.treeScroll < 0 {
		m.treeScroll = 0
	}
}

func (m *model) clampScroll() {
	if m.treeScroll < 0 {
		m.treeScroll = 0
	}
	m.ensureTreeVisible()
	if m.previewOffset < 0 {
		m.previewOffset = 0
	}
}

func (m *model) setStatus(s string) {
	m.status = s
	m.statusAt = time.Now()
}

func (m *model) View() string {
	if m.w <= 0 || m.h <= 0 {
		return "loading…"
	}
	if m.helpOpen {
		return m.viewHelp()
	}
	if m.logOpen {
		return m.viewLog()
	}
	if m.confirmReset {
		box := m.st.overlay.Render("Reset baseline to the current files?\n\nThis clears all changes.\n\n[y] reset    [n] cancel")
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
	}
	return m.viewMain()
}

func (m *model) viewMain() string {
	header := m.st.title.Render("nowdiff") + "  " +
		m.st.dim.Render(sanitize.Text(m.view.Root))
	if m.view.Branch != "" {
		header += "  " + m.st.branch.Render("["+sanitize.Text(m.view.Branch)+"]")
	}
	header += "  " + m.st.dim.Render(sanitize.Text(m.view.BaselineLabel))
	if m.filter != "" {
		header += "  " + m.st.warn.Render("filter: "+sanitize.Text(m.filter))
	}
	header = ansi.Truncate(header, m.w, "…")

	mainH := m.h - 2
	if mainH < 3 {
		mainH = 3
	}
	innerW := m.treeInnerWidth()
	innerH := m.treeInnerHeight()

	treeStyle := m.st.pane
	previewStyle := m.st.pane
	if m.focus == focusTree {
		treeStyle = m.st.paneFocused
	} else {
		previewStyle = m.st.paneFocused
	}

	left := buildPane(treeStyle, m.renderTree(innerW, innerH), innerW, innerH)
	rightW := m.w - innerW - 2
	if rightW < 12 {
		rightW = 12
	}
	right := buildPane(previewStyle, m.renderPreview(rightW-2, innerH), rightW-2, innerH)
	main := lipgloss.JoinHorizontal(lipgloss.Top, left, right)

	footer := m.renderFooter()
	view := lipgloss.JoinVertical(lipgloss.Left, header, main, footer)
	return view
}

func buildPane(st lipgloss.Style, content string, width, height int) string {
	lines := strings.Split(content, "\n")
	if len(lines) < height {
		pad := make([]string, height-len(lines))
		lines = append(lines, pad...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, l := range lines {
		l = ansi.Truncate(l, width, "…")
		if w := ansi.StringWidth(l); w < width {
			l += strings.Repeat(" ", width-w)
		}
		lines[i] = l
	}
	return st.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

func (m *model) renderTree(width, height int) string {
	if width < 4 {
		width = 4
	}
	var lines []string
	if m.filtering {
		lines = append(lines, m.st.dim.Render("filter: ")+m.filterInput.View())
	}
	visible := height
	start := m.treeScroll
	end := start + visible
	if end > len(m.rows) {
		end = len(m.rows)
	}
	for i := start; i < end; i++ {
		r := m.rows[i]
		lines = append(lines, m.renderRow(r, i == m.sel, width))
	}
	if len(m.rows) == 0 {
		msg := "no changes yet"
		if m.filter != "" {
			msg = "no matches"
		}
		lines = append(lines, m.st.dim.Render(msg))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderRow(r row, selected bool, width int) string {
	indent := strings.Repeat("  ", r.depth)
	var line string
	if r.dir {
		marker := "▾ "
		if m.collapsed[r.path] {
			marker = "▸ "
		}
		count := ""
		if r.count > 0 {
			count = m.st.dim.Render(fmt.Sprintf(" (%d)", r.count))
		}
		name := m.st.dir.Render(sanitize.Text(r.name) + "/")
		line = indent + m.st.dim.Render(marker) + name + count
	} else {
		status := m.st.dim.Render("·")
		stats := ""
		if r.change != nil {
			status = m.st.statusStyle(r.change.Status).Render(string(r.change.Status))
			if r.change.Binary {
				if imageproto.IsImage(r.path) {
					stats = m.st.dim.Render(" img")
				} else {
					stats = m.st.dim.Render(" bin")
				}
			} else if r.change.StatsKnown && (r.change.Added != 0 || r.change.Deleted != 0) {
				stats = " " + m.st.added.Render(fmt.Sprintf("+%d", r.change.Added)) + " " +
					m.st.deleted.Render(fmt.Sprintf("-%d", r.change.Deleted))
			}
			if time.Since(r.change.LastChanged) < 3*time.Second {
				stats += m.st.recent.Render(" ●")
			}
		}
		nameStyle := m.st.base
		if r.change == nil {
			nameStyle = m.st.dim
		}
		line = indent + status + " " + nameStyle.Render(sanitize.Text(r.name)) + stats
	}
	if selected {
		line = ansi.Truncate(line, width, "…")
		line = m.st.selected.Width(width).Render(line)
	} else {
		line = ansi.Truncate(line, width, "…")
	}
	return line
}

func (m *model) renderPreview(width, height int) string {
	if m.preview.path == "" {
		return m.st.dim.Render("select a file to preview")
	}
	lines, total := m.preview.render(width, height, m.previewOffset, m.st)
	m.previewTotal = total
	return strings.Join(lines, "\n")
}

func (m *model) renderFooter() string {
	if m.status != "" {
		return m.st.dim.Render(ansi.Truncate(sanitize.Text(m.status), m.w, "…"))
	}
	hint := "j/k · enter · d diff · p file · a all · f follow · / filter · l log · r reset · ? help · q quit"
	if m.focus == focusPreview {
		hint = "j/k scroll · tab back · d diff · p file · l log · ? help · q quit"
	}
	stats := fmt.Sprintf("M%d A%d D%d R%d  +%d -%d  %s",
		m.view.Stats.Modified, m.view.Stats.Added, m.view.Stats.Deleted, m.view.Stats.Renamed,
		m.view.Stats.LinesAdded, m.view.Stats.LinesDeleted, m.view.WatchMode)
	left := m.st.dim.Render(hint)
	if ansi.StringWidth(hint)+ansi.StringWidth(stats)+3 > m.w {
		return m.st.dim.Render(ansi.Truncate(stats, m.w, "…"))
	}
	pad := m.w - ansi.StringWidth(hint) - ansi.StringWidth(stats)
	return left + strings.Repeat(" ", maxInt(pad, 1)) + stats
}

func (m *model) viewHelp() string {
	lines := []string{
		m.st.title.Render("nowdiff — keys"),
		"",
		"  j / ↓        move down          k / ↑        move up",
		"  g / home     first              G / end      last",
		"  enter        expand / focus     ← / h        collapse / back",
		"  →            expand / preview   tab          switch pane",
		"  f            follow newest      a            show all files",
		"  t            cycle sort         d            unified / side-by-side",
		"  p            full file          /            filter",
		"  y            copy path          r            reset baseline",
		"  l            event log          ?            close help",
		"  q            quit               drag divider resize sidebar",
		"",
		m.st.dim.Render(helpMeta(m.view)),
	}
	box := m.st.overlay.Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
}

func helpMeta(v engine.View) string {
	meta := "Baseline: " + sanitize.Text(v.BaselineLabel)
	if v.Branch != "" {
		meta = "Branch: " + sanitize.Text(v.Branch) + "   " + meta
	}
	return meta + "   Watch: " + v.WatchMode.String()
}

func (m *model) viewLog() string {
	header := m.st.title.Render("event log") + "  " + m.st.dim.Render(fmt.Sprintf("%d events", len(m.view.Events)))
	var lines []string
	lines = append(lines, header, "")
	maxRows := m.h - 3
	if maxRows < 1 {
		maxRows = 1
	}
	events := m.view.Events
	start := len(events) - 1 - m.logOffset
	if start >= len(events) {
		start = len(events) - 1
	}
	for i := start; i >= 0 && len(lines) <= maxRows; i-- {
		ev := events[i]
		if ev.Status == 0 && ev.Note == "" {
			lines = append(lines, m.st.dim.Render("["+ev.Time.Format("15:04:05")+"] "+sanitize.Text(ev.Note)))
			continue
		}
		st := m.st.statusStyle(ev.Status)
		line := m.st.dim.Render("["+ev.Time.Format("15:04:05")+"] ") +
			st.Render(ev.Status.String()) + " " + sanitize.Text(ev.Path)
		if ev.OldPath != "" {
			line += m.st.dim.Render(" from " + sanitize.Text(ev.OldPath))
		}
		if ev.Note != "" {
			line += m.st.dim.Render("  [" + sanitize.Text(ev.Note) + "]")
		}
		if ev.Added != 0 || ev.Deleted != 0 {
			line += " " + m.st.added.Render(fmt.Sprintf("+%d", ev.Added)) +
				" " + m.st.deleted.Render(fmt.Sprintf("-%d", ev.Deleted))
		}
		lines = append(lines, ansi.Truncate(line, m.w, "…"))
	}
	lines = append(lines, "", m.st.dim.Render("esc/l close · j/k scroll"))
	return strings.Join(lines, "\n")
}

func parentPath(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func sortName(mode int) string {
	switch mode {
	case 1:
		return "status"
	case 2:
		return "recent"
	default:
		return "path"
	}
}

func modeName(mode previewMode) string {
	switch mode {
	case modeSide:
		return "side-by-side"
	case modeFull:
		return "full file"
	default:
		return "unified diff"
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
